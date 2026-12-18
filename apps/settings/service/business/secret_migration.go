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
	// Sealed values were in plain text.
	Sealed int
	// Cleared values had been deleted while still in plain text.
	Cleared int
	// FingerprintsBlanked is how many audit rows lost a plain hash.
	FingerprintsBlanked int64
	// Failed are the ids of the values that could not be sealed or cleared.
	Failed        []string
	KeysRewrapped int
}

// SecretMigrator is the setup step that makes stored secrets safe. In this
// order, it checks the KEK against a stored key, then for the settings its
// matches select seals every value in plain text, clears those deleted while
// still in plain text and blanks the plain hashes in the audit trail, and
// last rewraps tenant data keys still under a previous KEK. Every change has an
// audit row, and a re-run finds nothing left to do.
type SecretMigrator struct {
	refRepo   repository.ReferenceRepository
	valRepo   repository.SettingValRepository
	auditRepo repository.SettingAuditRepository
	box       *secrets.Box
	matches   []SettingMatch
}

// NewSecretMigrator returns the setup step over the settings matches select
// (SensitiveSettings).
func NewSecretMigrator(
	refRepo repository.ReferenceRepository,
	valRepo repository.SettingValRepository,
	auditRepo repository.SettingAuditRepository,
	box *secrets.Box,
	matches []SettingMatch,
) *SecretMigrator {
	return &SecretMigrator{refRepo: refRepo, valRepo: valRepo, auditRepo: auditRepo, box: box, matches: matches}
}

const rewrapBatch = 100

// Run executes the step. It reads across every tenant, so it elevates to
// the framework migration scope; each secret is still sealed under its own
// tenant's data key and bound to its own tenant, partition and key.
//
// A value that cannot be sealed or cleared is logged and counted, and does not
// fail the step: it is served as a secret either way, so one bad row must not
// hold back a release. A wrong KEK or a failing database does fail it.
func (m *SecretMigrator) Run(ctx context.Context) (SecretMigrationResult, error) {
	ctx = tenancy.WithFrameworkMigration(ctx)
	log := util.Log(ctx).WithField("step", "secrets")
	result := SecretMigrationResult{}

	if err := m.box.CheckKEK(ctx); err != nil {
		return result, fmt.Errorf("check the key-encryption key: %w", err)
	}

	for _, match := range m.matches {
		if err := m.migrate(ctx, match, &result); err != nil {
			return result, fmt.Errorf("migrate %s credential settings: %w", match.Module, err)
		}
	}

	// Sealing goes first, so a key problem in rewrapping never holds back
	// taking credentials out of plaintext.
	rewrapped, err := m.box.RewrapAll(ctx, rewrapBatch)
	result.KeysRewrapped = rewrapped
	if err != nil {
		return result, err
	}

	log = log.WithFields(map[string]any{
		"sealed": result.Sealed, "cleared": result.Cleared,
		"fingerprints_blanked": result.FingerprintsBlanked, "rewrapped_keys": result.KeysRewrapped,
	})
	if len(result.Failed) > 0 {
		log.WithField("failed", len(result.Failed)).WithField("failed_setting_ids", result.Failed).
			Error("secret settings migration left credentials in plain text")
		return result, nil
	}
	log.Info("secret settings migration complete")
	return result, nil
}

// migrate runs the step for the settings of one match. It returns only
// errors that are not about a single value.
func (m *SecretMigrator) migrate(ctx context.Context, match SettingMatch, result *SecretMigrationResult) error {
	listed, err := m.refRepo.ListByModuleAndObject(ctx, match.Module, match.Object)
	if err != nil {
		return fmt.Errorf("list settings: %w", err)
	}
	refs := make(map[string]*models.SettingRef, len(listed))
	ids := make([]string, 0, len(listed))
	for _, ref := range listed {
		if match.matchesRef(ref) {
			refs[ref.GetID()] = ref
			ids = append(ids, ref.GetID())
		}
	}

	live, err := m.valRepo.ListPlaintextByRefs(ctx, ids...)
	if err != nil {
		return fmt.Errorf("list plaintext values: %w", err)
	}
	if err = m.each(ctx, refs, live, "seal", m.seal, &result.Sealed, result); err != nil {
		return err
	}

	deleted, err := m.valRepo.ListDeletedPlaintextByRefs(ctx, ids...)
	if err != nil {
		return fmt.Errorf("list deleted plaintext values: %w", err)
	}
	if err = m.each(ctx, refs, deleted, "clear", m.clear, &result.Cleared, result); err != nil {
		return err
	}

	// Only now: the sealed values are committed, and the query skips any
	// setting that still has a value in plain text, deleted ones included.
	blanked, err := m.auditRepo.BlankUnkeyedFingerprints(ctx, ids...)
	result.FingerprintsBlanked += blanked
	if err != nil {
		return fmt.Errorf("blank audit fingerprints: %w", err)
	}
	return nil
}

// each applies change to every value, logging who wrote it last: never its
// content. A value that fails is logged and counted, and the rest go on.
func (m *SecretMigrator) each(
	ctx context.Context,
	refs map[string]*models.SettingRef,
	vals []*models.SettingVal,
	action string,
	change func(context.Context, *models.SettingRef, *models.SettingVal) (bool, error),
	done *int,
	result *SecretMigrationResult,
) error {
	for _, val := range vals {
		ref := refs[val.Ref]
		log := util.Log(ctx).WithFields(map[string]any{
			"step": "secrets", "action": action, "setting_id": val.GetID(),
			"module": ref.Module, "object": ref.Object, "object_id": ref.ObjectID,
			"name": ref.Name, "language": ref.Language,
			"tenant_id": val.TenantID, "partition_id": val.PartitionID, "last_writer": val.ModifiedBy,
		})
		ok, err := change(ctx, ref, val)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case err != nil:
			result.Failed = append(result.Failed, val.GetID())
			log.WithError(err).Error("could not migrate a plaintext credential setting")
		case ok:
			*done++
			log.Info("migrated a plaintext credential setting")
		}
		// Neither: another run or a request changed it first.
	}
	return nil
}

func (m *SecretMigrator) seal(ctx context.Context, ref *models.SettingRef, val *models.SettingVal) (bool, error) {
	if err := m.box.Seal(ctx, val, ref, val.Detail); err != nil {
		return false, fmt.Errorf("seal: %w", err)
	}
	// The value is unchanged, so its old fingerprint is the new keyed
	// one: an unkeyed hash of a credential would let audit readers
	// confirm guesses.
	entry := stepAudit(models.AuditActionSecretMigrate, ref, val)
	entry.OldFingerprint, entry.NewFingerprint = val.Fingerprint, val.Fingerprint
	return m.valRepo.SealInPlace(ctx, val, entry)
}

func (m *SecretMigrator) clear(ctx context.Context, ref *models.SettingRef, val *models.SettingVal) (bool, error) {
	return m.valRepo.ClearDeleted(ctx, val.GetID(), stepAudit(models.AuditActionSecretClear, ref, val))
}

// stepAudit is the audit row of one change. It belongs to the value's tenant
// and partition.
func stepAudit(action string, ref *models.SettingRef, val *models.SettingVal) *models.SettingAudit {
	entry := &models.SettingAudit{
		Ref:      ref.GetID(),
		Action:   action,
		Actor:    SecretMigrationActor,
		Module:   ref.Module,
		Object:   ref.Object,
		ObjectID: ref.ObjectID,
		Language: ref.Language,
		Name:     ref.Name,
		Secret:   true,
	}
	entry.TenantID = val.TenantID
	entry.PartitionID = val.PartitionID
	return entry
}
