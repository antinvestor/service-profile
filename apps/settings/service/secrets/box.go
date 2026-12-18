package secrets

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/tenancy"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

// DEKCacheTTL bounds how long a plaintext DEK stays in process memory.
const DEKCacheTTL = 10 * time.Minute

// ErrKeyMismatch reports a value sealed under a data key the tenant no longer has.
var ErrKeyMismatch = errors.New("secrets: value was sealed under another data key")

// KeyStore persists tenants' wrapped data keys.
type KeyStore interface {
	GetByTenant(ctx context.Context, tenantID string) (*models.TenantKey, error)
	Create(ctx context.Context, key *models.TenantKey) error
	Rewrap(ctx context.Context, key *models.TenantKey) (bool, error)
	ListNotWrappedBy(ctx context.Context, kekID string, limit int) ([]*models.TenantKey, error)
	ListWrappedBy(ctx context.Context, kekID string, limit int) ([]*models.TenantKey, error)
}

type cachedDEK struct {
	keyID   string
	kekID   string
	dek     []byte
	expires time.Time
}

// Box seals and opens secret setting values with per-tenant data keys.
type Box struct {
	ring  *KeyRing
	store KeyStore
	now   func() time.Time

	mu    sync.Mutex
	cache map[string]cachedDEK
}

// NewBox returns a Box over ring and store.
func NewBox(ring *KeyRing, store KeyStore) *Box {
	return &Box{ring: ring, store: store, now: time.Now, cache: map[string]cachedDEK{}}
}

// tenantScope binds ctx to every partition of one tenant: a tenant's data key
// is shared by its partitions, while RLS would otherwise show only the
// caller's partition.
func tenantScope(ctx context.Context, tenantID string) context.Context {
	return tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: "service_setting",
		Reason:      "tenant data key",
		TenantID:    tenantID,
	})
}

// dataKey returns the tenant's DEK, creating it on first use when create is
// set. A DEK wrapped by a KEK that is no longer active is rewrapped under the
// active one when it is loaded for a write.
func (b *Box) dataKey(ctx context.Context, tenantID, partitionID string, create bool) (cachedDEK, error) {
	if tenantID == "" {
		return cachedDEK{}, errors.New("secrets: a secret needs a tenant")
	}

	b.mu.Lock()
	entry, ok := b.cache[tenantID]
	if ok && b.now().After(entry.expires) {
		delete(b.cache, tenantID)
		ok = false
	}
	b.mu.Unlock()
	if ok && (!create || entry.kekID == b.ring.ActiveID()) {
		return entry, nil
	}

	scoped := tenantScope(ctx, tenantID)
	key, err := b.store.GetByTenant(scoped, tenantID)
	switch {
	case err == nil:
	case data.ErrorIsNoRows(err) && create:
		key, err = b.createKey(scoped, tenantID, partitionID)
		if err != nil {
			return cachedDEK{}, err
		}
	default:
		return cachedDEK{}, fmt.Errorf("load tenant data key: %w", err)
	}

	dek, err := b.ring.Unwrap(tenantID, key.KEKID, key.WrappedDEK)
	if err != nil {
		return cachedDEK{}, err
	}
	if create && key.KEKID != b.ring.ActiveID() {
		if err = b.rewrap(scoped, key, dek); err != nil {
			return cachedDEK{}, err
		}
	}

	entry = cachedDEK{keyID: key.GetID(), kekID: key.KEKID, dek: dek, expires: b.now().Add(DEKCacheTTL)}
	b.mu.Lock()
	b.cache[tenantID] = entry
	b.mu.Unlock()
	return entry, nil
}

func (b *Box) createKey(ctx context.Context, tenantID, partitionID string) (*models.TenantKey, error) {
	dek, err := NewDEK()
	if err != nil {
		return nil, err
	}
	kekID, wrapped, err := b.ring.Wrap(tenantID, dek)
	if err != nil {
		return nil, err
	}
	key := &models.TenantKey{Tenant: tenantID, KEKID: kekID, WrappedDEK: wrapped}
	key.TenantID = tenantID
	key.PartitionID = partitionID
	if err = b.store.Create(ctx, key); err != nil {
		if !data.ErrorIsDuplicateKey(err) {
			return nil, fmt.Errorf("create tenant data key: %w", err)
		}
		// Another request created the tenant's key first: use that one.
		return b.store.GetByTenant(ctx, tenantID)
	}
	return key, nil
}

func (b *Box) rewrap(ctx context.Context, key *models.TenantKey, dek []byte) error {
	kekID, wrapped, err := b.ring.Wrap(key.Tenant, dek)
	if err != nil {
		return err
	}
	key.KEKID, key.WrappedDEK = kekID, wrapped
	if _, err = b.store.Rewrap(ctx, key); err != nil {
		return fmt.Errorf("rewrap tenant data key: %w", err)
	}
	// Not updated means another writer rewrapped it first; either way the DEK
	// is unchanged.
	return nil
}

func aadFor(val *models.SettingVal, ref *models.SettingRef) []byte {
	return AssociatedData(val.TenantID, val.PartitionID,
		ref.Module, ref.Object, ref.ObjectID, ref.Language, ref.Name)
}

// Seal stores plaintext in val as a secret. val must already carry its tenant
// and partition (GenID), since they are bound into the ciphertext.
func (b *Box) Seal(ctx context.Context, val *models.SettingVal, ref *models.SettingRef, plaintext string) error {
	key, err := b.dataKey(ctx, val.TenantID, val.PartitionID, true)
	if err != nil {
		return err
	}
	nonce, ct, err := Seal(key.dek, aadFor(val, ref), []byte(plaintext))
	if err != nil {
		return err
	}
	fingerprint, err := SecretFingerprint(key.dek, []byte(plaintext))
	if err != nil {
		return err
	}
	val.Secret = true
	val.Detail = ""
	val.KeyID = key.keyID
	val.Nonce = nonce
	val.Ciphertext = ct
	val.Fingerprint = fingerprint
	return nil
}

// Open returns the plaintext of a secret val.
func (b *Box) Open(ctx context.Context, val *models.SettingVal, ref *models.SettingRef) (string, error) {
	if !val.Secret {
		return val.Detail, nil
	}
	key, err := b.dataKey(ctx, val.TenantID, val.PartitionID, false)
	if err != nil {
		return "", err
	}
	if key.keyID != val.KeyID {
		return "", ErrKeyMismatch
	}
	plaintext, err := Open(key.dek, aadFor(val, ref), val.Nonce, val.Ciphertext)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

// CheckKEK unwraps one stored tenant key, so that a wrong KEK under a known id
// is found before anything is sealed with it: a tenant without a data key yet
// would otherwise get one nothing else can open. It prefers a key under the
// active KEK. Without any stored key there is nothing to check.
func (b *Box) CheckKEK(ctx context.Context) error {
	keys, err := b.store.ListWrappedBy(ctx, b.ring.ActiveID(), 1)
	if err == nil && len(keys) == 0 {
		keys, err = b.store.ListNotWrappedBy(ctx, b.ring.ActiveID(), 1)
	}
	if err != nil {
		return fmt.Errorf("list tenant data keys: %w", err)
	}
	for _, key := range keys {
		if _, err = b.ring.Unwrap(key.Tenant, key.KEKID, key.WrappedDEK); err != nil {
			return fmt.Errorf("the configured KEK %q does not open tenant data key %s: %w",
				key.KEKID, key.GetID(), err)
		}
	}
	return nil
}

// RewrapAll rewraps every tenant data key that is not under the active KEK,
// in batches. It is idempotent and safe to run concurrently with requests.
// ctx must be allowed to see every tenant (the setup Job's migration scope).
func (b *Box) RewrapAll(ctx context.Context, batch int) (int, error) {
	rewrapped := 0
	for {
		keys, err := b.store.ListNotWrappedBy(ctx, b.ring.ActiveID(), batch)
		if err != nil {
			return rewrapped, fmt.Errorf("list tenant data keys: %w", err)
		}
		if len(keys) == 0 {
			return rewrapped, nil
		}
		batchRewrapped := 0
		for _, key := range keys {
			ok, rewrapErr := b.rewrapStored(ctx, key)
			if rewrapErr != nil {
				return rewrapped, rewrapErr
			}
			if ok {
				batchRewrapped++
			}
		}
		rewrapped += batchRewrapped
		if batchRewrapped == 0 {
			// Every key changed under us; the next run picks up what is left.
			return rewrapped, nil
		}
	}
}

// rewrapStored rewraps one stored key under the active KEK. A key changed
// since it was listed is left to the next pass, which lists it again only
// if it is still under another KEK.
func (b *Box) rewrapStored(ctx context.Context, key *models.TenantKey) (bool, error) {
	dek, err := b.ring.Unwrap(key.Tenant, key.KEKID, key.WrappedDEK)
	if err != nil {
		return false, err
	}
	kekID, wrapped, err := b.ring.Wrap(key.Tenant, dek)
	if err != nil {
		return false, err
	}
	key.KEKID, key.WrappedDEK = kekID, wrapped
	ok, err := b.store.Rewrap(ctx, key)
	if err != nil {
		return false, fmt.Errorf("rewrap tenant data key: %w", err)
	}
	return ok, nil
}
