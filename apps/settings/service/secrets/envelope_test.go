package secrets_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
)

func randomKey(t *testing.T) string {
	t.Helper()
	k := make([]byte, 32)
	_, err := rand.Read(k)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(k)
}

func TestParseKeyRing_RequiresActiveKey(t *testing.T) {
	good := randomKey(t)
	short := base64.StdEncoding.EncodeToString([]byte("too-short"))

	cases := []struct {
		name     string
		activeID string
		active   string
		previous string
		wantErr  string
	}{
		{name: "missing id", activeID: "", active: good, wantErr: "SETTINGS_KEK_ACTIVE_ID"},
		{name: "missing key", activeID: "k1", active: "", wantErr: "SETTINGS_KEK_ACTIVE"},
		{name: "not base64", activeID: "k1", active: "%%%", wantErr: "base64"},
		{name: "wrong length", activeID: "k1", active: short, wantErr: "32 bytes"},
		{name: "bad id", activeID: "k 1", active: good, wantErr: "key id"},
		{name: "previous malformed", activeID: "k1", active: good, previous: "k0", wantErr: "id:base64"},
		{
			name:     "previous repeats active id",
			activeID: "k1",
			active:   good,
			previous: "k1:" + good,
			wantErr:  "duplicate",
		},
		{name: "ok", activeID: "k1", active: good},
		{
			name:     "ok with previous",
			activeID: "k2",
			active:   good,
			previous: "k1:" + randomKey(t) + ", k0:" + randomKey(t),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ring, err := secrets.ParseKeyRing(tc.activeID, tc.active, tc.previous)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				// Errors never echo key material.
				require.NotContains(t, err.Error(), good)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.activeID, ring.ActiveID())
		})
	}
}

func TestKeyRing_WrapUnwrapAcrossRotation(t *testing.T) {
	oldKey := randomKey(t)
	oldRing, err := secrets.ParseKeyRing("k1", oldKey, "")
	require.NoError(t, err)

	dek, err := secrets.NewDEK()
	require.NoError(t, err)

	kekID, wrapped, err := oldRing.Wrap("tenant-a", dek)
	require.NoError(t, err)
	require.Equal(t, "k1", kekID)
	require.False(t, bytes.Contains(wrapped, dek), "wrapped DEK must not contain the DEK")

	// After rotation k1 is previous: it still unwraps, new wraps use k2.
	newRing, err := secrets.ParseKeyRing("k2", randomKey(t), "k1:"+oldKey)
	require.NoError(t, err)

	got, err := newRing.Unwrap("tenant-a", kekID, wrapped)
	require.NoError(t, err)
	require.Equal(t, dek, got)

	kekID2, _, err := newRing.Wrap("tenant-a", dek)
	require.NoError(t, err)
	require.Equal(t, "k2", kekID2)

	// A wrapped DEK is bound to its tenant.
	_, err = newRing.Unwrap("tenant-b", kekID, wrapped)
	require.Error(t, err)

	// Once k1 is dropped the DEK cannot be unwrapped.
	droppedRing, err := secrets.ParseKeyRing("k2", randomKey(t), "")
	require.NoError(t, err)
	_, err = droppedRing.Unwrap("tenant-a", kekID, wrapped)
	require.ErrorIs(t, err, secrets.ErrUnknownKEK)
}

func TestSealOpen_BindsAssociatedData(t *testing.T) {
	dek, err := secrets.NewDEK()
	require.NoError(t, err)

	aad := secrets.AssociatedData("tenant-a", "partition-a", "Fincra", "Fincra", "Default", "", "tenant:a")
	nonce, ct, err := secrets.Seal(dek, aad, []byte(`{"X-FINCRA_SECRET_KEY":"sk_live_123"}`))
	require.NoError(t, err)
	require.NotContains(t, string(ct), "sk_live_123")

	pt, err := secrets.Open(dek, aad, nonce, ct)
	require.NoError(t, err)
	require.JSONEq(t, `{"X-FINCRA_SECRET_KEY":"sk_live_123"}`, string(pt))

	others := map[string][]byte{
		"tenant":    secrets.AssociatedData("tenant-b", "partition-a", "Fincra", "Fincra", "Default", "", "tenant:a"),
		"partition": secrets.AssociatedData("tenant-a", "partition-b", "Fincra", "Fincra", "Default", "", "tenant:a"),
		"name":      secrets.AssociatedData("tenant-a", "partition-a", "Fincra", "Fincra", "Default", "", "tenant:b"),
		"module":    secrets.AssociatedData("tenant-a", "partition-a", "Pawapay", "Fincra", "Default", "", "tenant:a"),
		// Field boundaries are unambiguous: shifting text between fields changes the AAD.
		"shifted": secrets.AssociatedData("tenant-apartition-a", "", "Fincra", "Fincra", "Default", "", "tenant:a"),
	}
	for name, other := range others {
		_, err = secrets.Open(dek, other, nonce, ct)
		require.Error(t, err, "opening with a different %s must fail", name)
	}

	otherDEK, err := secrets.NewDEK()
	require.NoError(t, err)
	_, err = secrets.Open(otherDEK, aad, nonce, ct)
	require.Error(t, err, "another tenant's DEK must not decrypt")
}

func TestFingerprint(t *testing.T) {
	dek, err := secrets.NewDEK()
	require.NoError(t, err)
	otherDEK, err := secrets.NewDEK()
	require.NoError(t, err)

	fingerprint := func(key []byte, v string) string {
		fp, fpErr := secrets.SecretFingerprint(key, []byte(v))
		require.NoError(t, fpErr)
		return fp
	}
	fp := fingerprint(dek, "value")
	require.Len(t, fp, secrets.FingerprintLength)
	require.Equal(t, fp, fingerprint(dek, "value"), "stable for one tenant")
	require.NotEqual(t, fp, fingerprint(dek, "value2"))
	require.NotEqual(t, fp, fingerprint(otherDEK, "value"), "keyed per tenant")
	require.NotContains(t, fp, "value")

	require.Len(t, secrets.PlainFingerprint("value"), secrets.FingerprintLength)
	require.Empty(t, secrets.PlainFingerprint(""))
}
