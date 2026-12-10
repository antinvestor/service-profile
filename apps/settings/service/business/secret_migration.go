package business

import (
	"context"
	"fmt"

	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
)

// SecretMigrationActor is the audit actor of the setup step that seals
// plaintext credentials.
const SecretMigrationActor = "service_setting:setup:secret_migration"

// CredentialKey is where an integration reads its connection credentials:
// every setting under Module, Object and ObjectID holds one connection's
// credential map (the setting name is the connection, e.g.
// "tenant:<tid>/partition:<pid>").
type CredentialKey struct {
	Module   string
	Object   string
	ObjectID string
}

// KnownCredentialKeys are the settings the integrations read credentials
// from, with each integration's default SETTINGS_INTEGRATION_NAME (module and
// object) and SETTINGS_INTEGRATION_ID (object id) as deployed:
// service-payment apps/integrations/*/config and service-notification
// apps/integrations/*/config plus the WhatsApp release values.
func KnownCredentialKeys() []CredentialKey {
	return []CredentialKey{
		{Module: "Fincra", Object: "Fincra", ObjectID: "Default"},
		{Module: "Pawapay", Object: "Pawapay", ObjectID: "Default"},
		{Module: "Paysafe", Object: "Paysafe", ObjectID: "Default"},
		{Module: "Yellowcard", Object: "Yellowcard", ObjectID: "Default"},
		{Module: "polar", Object: "polar", ObjectID: "polar"},
		{Module: "Airtel", Object: "Airtel", ObjectID: "Default"},
		{Module: "Mpesa", Object: "Mpesa", ObjectID: "Default"},
		{Module: "MtnMomo", Object: "MtnMomo", ObjectID: "Default"},
		{Module: "Jenga", Object: "Jenga", ObjectID: "Default"},
		{Module: "WhatsApp", Object: "WhatsApp", ObjectID: "notification.whatsapp"},
		{Module: "Africastalking", Object: "Africastalking", ObjectID: "Default"},
	}
}

// SecretMigrationResult counts what one run did.
type SecretMigrationResult struct {
	Sealed        int
	KeysRewrapped int
}

// SecretMigrator is the setup step that makes stored secrets safe: it
// rewraps tenant data keys still under a previous KEK, then seals every
// plaintext value under a known credential key in place, with an audit row
// for each. Both parts are idempotent: a re-run finds nothing left to do.
type SecretMigrator struct {
	refRepo repository.ReferenceRepository
	valRepo repository.SettingValRepository
	box     *secrets.Box
	keys    []CredentialKey
}

// NewSecretMigrator returns the setup step over keys.
func NewSecretMigrator(
	refRepo repository.ReferenceRepository,
	valRepo repository.SettingValRepository,
	box *secrets.Box,
	keys []CredentialKey,
) *SecretMigrator {
	return &SecretMigrator{refRepo: refRepo, valRepo: valRepo, box: box, keys: keys}
}

const rewrapBatch = 100

// Run executes the step. It reads across every tenant, so it elevates to
// the framework migration scope; each secret is still sealed under its own
// tenant's data key and bound to its own tenant, partition and key.
func (m *SecretMigrator) Run(ctx context.Context) (SecretMigrationResult, error) {
	ctx = tenancy.WithFrameworkMigration(ctx)
	log := util.Log(ctx).WithField("step", "secrets")
	result := SecretMigrationResult{}

	for _, key := range m.keys {
		refs, listErr := m.refRepo.ListByObject(ctx, key.Module, key.Object, key.ObjectID)
		if listErr != nil {
			return result, fmt.Errorf("list %s credential settings: %w", key.Module, listErr)
		}
		sealed, sealErr := m.sealRefs(ctx, refs)
		result.Sealed += sealed
		if sealErr != nil {
			return result, sealErr
		}
		if sealed > 0 {
			log.WithField("module", key.Module).WithField("sealed", sealed).
				Info("sealed plaintext credential settings")
		}
	}

	// Sealing goes first, so a key problem in rewrapping never holds back
	// taking credentials out of plaintext.
	rewrapped, err := m.box.RewrapAll(ctx, rewrapBatch)
	result.KeysRewrapped = rewrapped
	if err != nil {
		return result, err
	}

	log.WithField("sealed", result.Sealed).WithField("rewrapped_keys", result.KeysRewrapped).
		Info("secret settings migration complete")
	return result, nil
}

func (m *SecretMigrator) sealRefs(ctx context.Context, refs []*models.SettingRef) (int, error) {
	if len(refs) == 0 {
		return 0, nil
	}
	byID := make(map[string]*models.SettingRef, len(refs))
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		byID[ref.GetID()] = ref
		ids = append(ids, ref.GetID())
	}

	vals, err := m.valRepo.ListPlaintextByRefs(ctx, ids...)
	if err != nil {
		return 0, fmt.Errorf("list plaintext credential values: %w", err)
	}

	sealed := 0
	for _, val := range vals {
		ref := byID[val.Ref]
		if err = m.box.Seal(ctx, val, ref, val.Detail); err != nil {
			return sealed, fmt.Errorf("seal setting %s: %w", val.GetID(), err)
		}
		// The value is unchanged, so its old fingerprint is the new keyed
		// one: an unkeyed hash of a credential would let audit readers
		// confirm guesses.
		oldFingerprint := val.Fingerprint
		entry := &models.SettingAudit{
			Ref:            ref.GetID(),
			Action:         models.AuditActionSecretMigrate,
			Actor:          SecretMigrationActor,
			Module:         ref.Module,
			Object:         ref.Object,
			ObjectID:       ref.ObjectID,
			Language:       ref.Language,
			Name:           ref.Name,
			Secret:         true,
			OldFingerprint: oldFingerprint,
			NewFingerprint: val.Fingerprint,
		}
		// The audit row belongs to the value's tenant and partition.
		entry.TenantID = val.TenantID
		entry.PartitionID = val.PartitionID
		ok, sealErr := m.valRepo.SealInPlace(ctx, val, entry)
		if sealErr != nil {
			return sealed, fmt.Errorf("store sealed setting %s: %w", val.GetID(), sealErr)
		}
		// Not updated: another run sealed or changed it first.
		if ok {
			sealed++
		}
	}
	return sealed, nil
}
