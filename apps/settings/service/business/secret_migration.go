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

// SecretMigrationResult counts what one run did.
type SecretMigrationResult struct {
	Sealed        int
	KeysRewrapped int
}

// SecretMigrator is the setup step that makes stored secrets safe: it
// rewraps tenant data keys still under a previous KEK, then seals every
// plaintext value under a sensitive key in place, with an audit row
// for each. Both parts are idempotent: a re-run finds nothing left to do.
type SecretMigrator struct {
	refRepo repository.ReferenceRepository
	valRepo repository.SettingValRepository
	box     *secrets.Box
	matches []SettingMatch
}

// NewSecretMigrator returns the setup step over the settings matches select
// (SensitiveSettings).
func NewSecretMigrator(
	refRepo repository.ReferenceRepository,
	valRepo repository.SettingValRepository,
	box *secrets.Box,
	matches []SettingMatch,
) *SecretMigrator {
	return &SecretMigrator{refRepo: refRepo, valRepo: valRepo, box: box, matches: matches}
}

const rewrapBatch = 100

// Run executes the step. It reads across every tenant, so it elevates to
// the framework migration scope; each secret is still sealed under its own
// tenant's data key and bound to its own tenant, partition and key.
func (m *SecretMigrator) Run(ctx context.Context) (SecretMigrationResult, error) {
	ctx = tenancy.WithFrameworkMigration(ctx)
	log := util.Log(ctx).WithField("step", "secrets")
	result := SecretMigrationResult{}

	for _, match := range m.matches {
		refs, listErr := m.refRepo.ListByModuleAndObject(ctx, match.Module, match.Object)
		if listErr != nil {
			return result, fmt.Errorf("list %s credential settings: %w", match.Module, listErr)
		}
		sealed, sealErr := m.sealRefs(ctx, refs)
		result.Sealed += sealed
		if sealErr != nil {
			return result, sealErr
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
			util.Log(ctx).WithFields(map[string]any{
				"step": "secrets", "module": ref.Module, "object": ref.Object, "object_id": ref.ObjectID,
				"name": ref.Name, "language": ref.Language, "partition_id": val.PartitionID,
			}).Info("sealed a plaintext credential setting")
		}
	}
	return sealed, nil
}
