// Package secrets implements envelope encryption for secret settings.
//
// Each tenant has one random data-encryption key (DEK). The DEK is stored
// wrapped (AES-256-GCM) by a key-encryption key (KEK) that only the settings
// service holds; KEKs come from a SOPS-managed Kubernetes Secret through the
// environment. A KEK ring has one active key, used for every new wrap, and
// any number of previous keys that still unwrap DEKs wrapped before a
// rotation.
//
// Secret values are sealed with AES-256-GCM under the tenant's DEK. The
// associated data binds the ciphertext to its tenant, partition and full
// setting key, so a ciphertext copied to another row does not open.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	// KeySize is the size of every KEK and DEK (AES-256).
	KeySize = 32
	// FingerprintLength is the number of hex characters in a fingerprint.
	FingerprintLength = 12

	aadVersion         = "service_setting/secret/v1"
	wrapAADVersion     = "service_setting/dek/v1"
	fingerprintKeyInfo = "service_setting/fingerprint/v1"
)

var (
	// ErrUnknownKEK reports a wrapped DEK whose KEK is not in the ring.
	ErrUnknownKEK = errors.New("secrets: unknown key-encryption key id")

	keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// KeyRing holds the KEKs: the active one and those still accepted for unwrap.
type KeyRing struct {
	activeID string
	keys     map[string][]byte
}

// ParseKeyRing builds a ring from configuration. active is the base64 of a
// 32-byte key; previous is a comma-separated list of id:base64 entries. The
// active key is mandatory: there is no default. Errors never echo key material.
func ParseKeyRing(activeID, active, previous string) (*KeyRing, error) {
	activeID = strings.TrimSpace(activeID)
	if activeID == "" {
		return nil, errors.New("secrets: SETTINGS_KEK_ACTIVE_ID is required")
	}
	if strings.TrimSpace(active) == "" {
		return nil, errors.New("secrets: SETTINGS_KEK_ACTIVE is required")
	}

	ring := &KeyRing{activeID: activeID, keys: map[string][]byte{}}
	if err := ring.add(activeID, active); err != nil {
		return nil, err
	}

	for _, entry := range strings.Split(previous, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, key, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, errors.New("secrets: SETTINGS_KEK_PREVIOUS entries must be id:base64")
		}
		if err := ring.add(strings.TrimSpace(id), key); err != nil {
			return nil, err
		}
	}
	return ring, nil
}

func (r *KeyRing) add(id, encoded string) error {
	if !keyIDPattern.MatchString(id) {
		return fmt.Errorf("secrets: invalid key id %q", id)
	}
	if _, exists := r.keys[id]; exists {
		return fmt.Errorf("secrets: duplicate key id %q", id)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return fmt.Errorf("secrets: key %q is not valid base64", id)
	}
	if len(key) != KeySize {
		return fmt.Errorf("secrets: key %q must be %d bytes", id, KeySize)
	}
	r.keys[id] = key
	return nil
}

// ActiveID is the id of the KEK used for new wraps.
func (r *KeyRing) ActiveID() string { return r.activeID }

// Wrap encrypts a DEK for tenantID under the active KEK. The result is
// nonce || ciphertext.
func (r *KeyRing) Wrap(tenantID string, dek []byte) (string, []byte, error) {
	nonce, ct, err := Seal(r.keys[r.activeID], wrapAAD(tenantID), dek)
	if err != nil {
		return "", nil, fmt.Errorf("wrap dek: %w", err)
	}
	return r.activeID, append(nonce, ct...), nil
}

// Unwrap decrypts a DEK wrapped for tenantID under the KEK kekID.
func (r *KeyRing) Unwrap(tenantID, kekID string, wrapped []byte) ([]byte, error) {
	kek, ok := r.keys[kekID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKEK, kekID)
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	if len(wrapped) < gcm.NonceSize() {
		return nil, errors.New("secrets: wrapped key is truncated")
	}
	dek, err := Open(kek, wrapAAD(tenantID), wrapped[:gcm.NonceSize()], wrapped[gcm.NonceSize():])
	if err != nil {
		return nil, fmt.Errorf("unwrap dek: %w", err)
	}
	if len(dek) != KeySize {
		return nil, errors.New("secrets: unwrapped key has the wrong size")
	}
	return dek, nil
}

// NewDEK returns a fresh random data-encryption key.
func NewDEK() ([]byte, error) {
	dek := make([]byte, KeySize)
	if _, err := rand.Read(dek); err != nil {
		return nil, fmt.Errorf("generate dek: %w", err)
	}
	return dek, nil
}

// AssociatedData encodes a secret's address. Every field is length-prefixed,
// so moving text from one field to the next changes the result.
func AssociatedData(tenantID, partitionID, module, object, objectID, language, name string) []byte {
	return encodeFields(aadVersion, tenantID, partitionID, module, object, objectID, language, name)
}

func wrapAAD(tenantID string) []byte { return encodeFields(wrapAADVersion, tenantID) }

func encodeFields(fields ...string) []byte {
	var out []byte
	for _, f := range fields {
		out = binary.BigEndian.AppendUint32(out, uint32(len(f))) //nolint:gosec // field lengths are far below 2^32
		out = append(out, f...)
	}
	return out
}

// Seal encrypts plaintext under key with AES-256-GCM and a random nonce.
func Seal(key, aad, plaintext []byte) ([]byte, []byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("generate nonce: %w", err)
	}
	return nonce, gcm.Seal(nil, nonce, plaintext, aad), nil
}

// Open decrypts a ciphertext produced by Seal with the same key and aad.
func Open(key, aad, nonce, ciphertext []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("secrets: invalid nonce")
	}
	pt, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, errors.New("secrets: ciphertext does not authenticate")
	}
	return pt, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("secrets: key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	return cipher.NewGCM(block)
}

// SecretFingerprint identifies a secret value without revealing it: an
// HMAC-SHA-256 keyed per tenant (derived from the DEK), truncated. A keyed
// hash stops anyone holding a fingerprint from confirming guesses offline.
func SecretFingerprint(dek, plaintext []byte) (string, error) {
	key, err := hkdf.Key(sha256.New, dek, nil, fingerprintKeyInfo, KeySize)
	if err != nil {
		return "", fmt.Errorf("derive fingerprint key: %w", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(plaintext)
	return hex.EncodeToString(mac.Sum(nil))[:FingerprintLength], nil
}

// PlainFingerprint identifies a non-secret value in the audit trail; empty
// for an empty value.
func PlainFingerprint(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])[:FingerprintLength]
}
