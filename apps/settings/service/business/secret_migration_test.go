package business_test

import (
	"bytes"
	"context"
	"testing"

	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/settings/service/business"
	"github.com/antinvestor/service-profile/apps/settings/service/models"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
	"github.com/antinvestor/service-profile/apps/settings/tests"
)

// migrationFixture is a settings database as earlier versions left it.
type migrationFixture struct {
	ts     *SettingsTestSuite
	ctx    context.Context
	svc    *frame.Service
	pool   pool.Pool
	system context.Context
}

func (ts *SettingsTestSuite) migrationFixture(t *testing.T, dep *definition.DependencyOption) *migrationFixture {
	ctx, svc := ts.CreateService(t, dep)
	return &migrationFixture{
		ts: ts, ctx: ctx, svc: svc, system: tenancy.WithFrameworkMigration(ctx),
		pool: svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName),
	}
}

func (f *migrationFixture) run(
	ctx context.Context, ring *secrets.KeyRing,
) (business.SecretMigrationResult, error) {
	return f.runFor(ctx, ring, business.SensitiveSettings())
}

// runFor runs the step for the given list instead of the platform's.
func (f *migrationFixture) runFor(
	ctx context.Context, ring *secrets.KeyRing, matches []business.SettingMatch,
) (business.SecretMigrationResult, error) {
	workMan := f.svc.WorkManager()
	return business.NewSecretMigrator(
		repository.NewReferenceRepository(ctx, f.pool, workMan),
		repository.NewSettingValRepository(ctx, f.pool, workMan),
		repository.NewSettingAuditRepository(ctx, f.pool, workMan),
		f.ts.NewBox(ctx, f.svc, ring), matches,
	).Run(ctx)
}

// store writes a plain value under ctx's tenancy.
func (f *migrationFixture) store(
	ctx context.Context, t *testing.T, key *settingsv1.Setting, value string,
) (*models.SettingRef, *models.SettingVal) {
	t.Helper()
	ref := &models.SettingRef{
		Module: key.GetModule(), Object: key.GetObject(), ObjectID: key.GetObjectId(),
		Language: key.GetLang(), Name: key.GetName(),
	}
	require.NoError(t, repository.NewReferenceRepository(ctx, f.pool, f.svc.WorkManager()).Create(ctx, ref))
	val := &models.SettingVal{Ref: ref.GetID(), Detail: value}
	require.NoError(t, f.ts.valRepo(ctx, f.svc).Create(ctx, val))
	return ref, val
}

func (f *migrationFixture) softDelete(t *testing.T, ref *models.SettingRef, val *models.SettingVal) {
	t.Helper()
	require.NoError(t, f.pool.DB(f.system, false).Delete(&models.SettingVal{}, "id = ?", val.GetID()).Error)
	require.NoError(t, f.pool.DB(f.system, false).Delete(&models.SettingRef{}, "id = ?", ref.GetID()).Error)
}

// raw reads a value's row, deleted or not.
func (f *migrationFixture) raw(t *testing.T, val *models.SettingVal) models.SettingVal {
	t.Helper()
	var row models.SettingVal
	require.NoError(t, f.pool.DB(f.system, false).Unscoped().First(&row, "id = ?", val.GetID()).Error)
	return row
}

func (f *migrationFixture) audit(
	t *testing.T, ref *models.SettingRef, action string, secret bool, oldFP, newFP string,
) *models.SettingAudit {
	t.Helper()
	row := &models.SettingAudit{
		Ref: ref.GetID(), Action: action, Actor: "someone", Module: ref.Module, Name: ref.Name,
		Secret: secret, OldFingerprint: oldFP, NewFingerprint: newFP,
	}
	require.NoError(t, f.pool.DB(f.system, false).Create(row).Error)
	return row
}

func (f *migrationFixture) fingerprints(t *testing.T, row *models.SettingAudit) [2]string {
	t.Helper()
	var got models.SettingAudit
	require.NoError(t, f.pool.DB(f.system, false).First(&got, "id = ?", row.GetID()).Error)
	return [2]string{got.OldFingerprint, got.NewFingerprint}
}

func (f *migrationFixture) tenantKeys(t *testing.T) int64 {
	t.Helper()
	var count int64
	require.NoError(t, f.pool.DB(f.system, false).Model(&models.TenantKey{}).Count(&count).Error)
	return count
}

func smtpHostKey() *settingsv1.Setting {
	return &settingsv1.Setting{Module: "notification", Object: "smtp_host", ObjectId: "default", Name: "notification"}
}

// One row that cannot be sealed, here for want of a tenant, is reported and
// left as it was; every other row is still sealed and the step succeeds.
func (ts *SettingsTestSuite) TestSecretMigration_ABadRowDoesNotStopTheStep() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)

		before, beforeVal := f.store(a.owner, t, fincraKey("tenant:first"), "plain-first")
		bad, badVal := f.store(f.system, t, fincraKey("tenant:bad"), "plain-bad")
		badAudit := f.audit(t, bad, models.AuditActionCreate, false, "", secrets.PlainFingerprint("plain-bad"))
		_, afterVal := f.store(a.owner, t, fincraKey("tenant:last"), "plain-last")
		_, otherVal := f.store(a.owner, t,
			&settingsv1.Setting{Module: "WhatsApp", Object: "WhatsApp", ObjectId: "x", Name: "route"}, "plain-other")
		require.Empty(t, badVal.TenantID)

		var logs bytes.Buffer
		logger := util.NewLogger(f.ctx, util.WithLogOutput(&logs), util.WithLogNoColor(true))
		ctx := util.ContextWithLogger(f.ctx, logger)
		result, err := f.run(ctx, ts.FreshKeyRing())
		require.NoError(t, err, "a bad row does not fail the release")
		require.Equal(t, 3, result.Sealed)
		require.Equal(t, []string{badVal.GetID()}, result.Failed)

		for _, val := range []*models.SettingVal{beforeVal, afterVal, otherVal} {
			row := f.raw(t, val)
			require.True(t, row.Secret)
			require.Empty(t, row.Detail)
		}
		row := f.raw(t, badVal)
		require.False(t, row.Secret)
		require.Equal(t, "plain-bad", row.Detail, "nothing is lost")
		require.NotEmpty(t, f.fingerprints(t, badAudit)[1], "its trail waits until it is sealed")

		require.Contains(t, logs.String(), badVal.GetID(), "the bad row is named")
		require.Contains(t, logs.String(), "ERR")
		require.Contains(t, logs.String(), "failed_setting_ids", "and reported again at the end")
		require.Contains(t, logs.String(), a.partitionID)
		require.Contains(t, logs.String(), before.Name)
		require.NotEmpty(t, beforeVal.ModifiedBy)
		require.Contains(t, logs.String(), beforeVal.ModifiedBy, "the last writer is named")
		require.NotContains(t, logs.String(), "plain-", "no value is logged")
	})
}

// A wrong KEK under the id in use is found before anything is sealed.
func (ts *SettingsTestSuite) TestSecretMigration_AWrongKEKSealsNothing() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a, b := ts.seedPartition(f.ctx, f.svc), ts.seedPartition(f.ctx, f.svc)
		ring := ts.KeyRingFor("k1", tests.RandomKEK(t), "")
		_, err := ts.NewBusiness(f.ctx, f.svc, ring).Set(a.owner,
			&settingsv1.SetRequest{Key: fincraKey("sealed"), Value: "v"})
		require.NoError(t, err)
		// Another tenant, without a data key yet.
		ref, val := f.store(b.owner, t, fincraKey("plain"), "still-plain")
		deletedRef, deleted := f.store(b.owner, t, fincraKey("gone"), "deleted-plain")
		f.softDelete(t, deletedRef, deleted)
		audit := f.audit(t, ref, models.AuditActionCreate, false, "", "abc")

		_, err = f.run(f.ctx, ts.KeyRingFor("k1", tests.RandomKEK(t), ""))
		require.ErrorContains(t, err, "does not open tenant data key")
		require.Equal(t, "still-plain", f.raw(t, val).Detail)
		require.Equal(t, "deleted-plain", f.raw(t, deleted).Detail)
		require.Equal(t, "abc", f.fingerprints(t, audit)[1])
		require.EqualValues(t, 1, f.tenantKeys(t), "no data key is made under a wrong KEK")

		// A rotation is not a wrong key: the stored keys open with the
		// previous KEK.
		rotated := tests.RandomKEK(t)
		_, err = f.run(f.ctx, ts.KeyRingFor("k2", rotated, "k1:"+tests.RandomKEK(t)))
		require.Error(t, err, "a wrong previous KEK is found too")
		require.Equal(t, "still-plain", f.raw(t, val).Detail)

		result, err := f.run(f.ctx, ring)
		require.NoError(t, err)
		require.Equal(t, 1, result.Sealed)
	})
}

// Values deleted while still in plain text are cleared, and nothing else is.
func (ts *SettingsTestSuite) TestSecretMigration_ClearsDeletedPlainValuesOnly() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		ring := ts.FreshKeyRing()
		nb := ts.NewBusiness(f.ctx, f.svc, ring)

		goneRef, gone := f.store(a.owner, t, fincraKey("gone"), "deleted-credential")
		f.softDelete(t, goneRef, gone)
		liveKey := fincraKey("live")
		_, live := f.store(a.owner, t, liveKey, "live-credential")
		plainGoneRef, plainGone := f.store(a.owner, t, smtpHostKey(), "deleted-host")
		f.softDelete(t, plainGoneRef, plainGone)
		_, plainLive := f.store(a.owner, t,
			&settingsv1.Setting{Module: "app_ui", Object: "theme", ObjectId: "default", Name: "n"}, "live-theme")
		sealed, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: fincraKey("sealed"), Value: "sealed-credential"})
		require.NoError(t, err)
		_, err = nb.Delete(a.owner, &settingsv1.DeleteRequest{Key: fincraKey("sealed")})
		require.NoError(t, err)

		result, err := f.run(f.ctx, ring)
		require.NoError(t, err)
		require.Equal(t, 1, result.Cleared)
		require.Equal(t, 1, result.Sealed)

		row := f.raw(t, gone)
		require.Empty(t, row.Detail)
		require.True(t, row.DeletedAt.Valid, "it stays deleted")
		require.Empty(t, f.raw(t, live).Detail)
		resolved, err := nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: liveKey})
		require.NoError(t, err)
		require.Equal(t, "live-credential", resolved.GetData().GetValue(), "a live value is sealed, never cleared")
		require.Equal(t, "deleted-host", f.raw(t, plainGone).Detail, "not on the list")
		require.Equal(t, "live-theme", f.raw(t, plainLive).Detail, "not on the list")
		require.NotEmpty(t, f.raw(t, &models.SettingVal{BaseModel: live.BaseModel}).Ciphertext)
		deletedSealed := models.SettingVal{}
		deletedSealed.ID = sealed.GetData().GetId()
		require.NotEmpty(t, f.raw(t, &deletedSealed).Ciphertext, "a sealed value is left alone")

		var audits []models.SettingAudit
		require.NoError(t, f.pool.DB(f.system, false).Find(&audits, "action = ?", models.AuditActionSecretClear).Error)
		require.Len(t, audits, 1)
		require.Equal(t, goneRef.GetID(), audits[0].Ref)
		require.Equal(t, a.partitionID, audits[0].PartitionID)
		require.Empty(t, audits[0].OldFingerprint)

		again, err := f.run(f.ctx, ring)
		require.NoError(t, err)
		require.Empty(t, again.Failed)
		require.Zero(t, again.Cleared+again.Sealed)
		require.Zero(t, again.FingerprintsBlanked)
	})
}

// ClearDeleted refuses a value that is not deleted, whatever it is asked.
func (ts *SettingsTestSuite) TestClearDeleted_NeverTouchesALiveValue() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		ref, val := f.store(a.owner, t, fincraKey("live"), "live-credential")
		cleared, err := ts.valRepo(f.ctx, f.svc).ClearDeleted(f.system, val.GetID(),
			&models.SettingAudit{Ref: ref.GetID(), Action: models.AuditActionSecretClear})
		require.NoError(t, err)
		require.False(t, cleared)
		require.Equal(t, "live-credential", f.raw(t, val).Detail)
	})
}

// Sealing a credential removes the plain hashes of it from the audit trail,
// keeps the keyed ones, and leaves other settings' trails alone.
func (ts *SettingsTestSuite) TestSecretMigration_BlanksPlainHashesInTheTrail() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		ring := ts.FreshKeyRing()
		one, two := secrets.PlainFingerprint("one"), secrets.PlainFingerprint("two")

		plainRef, _ := f.store(a.owner, t, fincraKey("plain"), "two")
		created := f.audit(t, plainRef, models.AuditActionCreate, false, "", one)
		updated := f.audit(t, plainRef, models.AuditActionUpdate, false, one, two)

		// Sealed by an earlier version, when an admin replaced a plain value.
		sealed, err := ts.NewBusiness(f.ctx, f.svc, ring).Set(a.owner,
			&settingsv1.SetRequest{Key: fincraKey("sealed"), Value: "now sealed"})
		require.NoError(t, err)
		keyed := sealed.GetData().GetFingerprint()
		var sealedVal models.SettingVal
		require.NoError(t, f.pool.DB(f.system, false).First(&sealedVal, "id = ?", sealed.GetData().GetId()).Error)
		sealedRef := &models.SettingRef{Module: "Fincra", Name: "sealed"}
		sealedRef.ID = sealedVal.Ref
		replaced := f.audit(t, sealedRef, models.AuditActionUpdate, true, one, keyed)
		read := f.audit(t, sealedRef, models.AuditActionSecretRead, true, keyed, keyed)

		goneRef, gone := f.store(a.owner, t, fincraKey("gone"), "one")
		f.softDelete(t, goneRef, gone)
		removed := f.audit(t, goneRef, models.AuditActionDelete, false, one, "")

		ordinaryRef, _ := f.store(a.owner, t, smtpHostKey(), "two")
		ordinary := f.audit(t, ordinaryRef, models.AuditActionUpdate, false, one, two)

		result, err := f.run(f.ctx, ring)
		require.NoError(t, err)
		require.EqualValues(t, 4, result.FingerprintsBlanked)

		require.Equal(t, [2]string{}, f.fingerprints(t, created))
		require.Equal(t, [2]string{}, f.fingerprints(t, updated))
		require.Equal(t, [2]string{}, f.fingerprints(t, removed))
		require.Equal(t, [2]string{"", keyed}, f.fingerprints(t, replaced))
		require.Equal(t, [2]string{keyed, keyed}, f.fingerprints(t, read), "keyed fingerprints stay")
		require.Equal(t, [2]string{one, two}, f.fingerprints(t, ordinary), "not on the list")

		var migrated models.SettingAudit
		require.NoError(t, f.pool.DB(f.system, false).
			First(&migrated, "ref = ? AND action = ?", plainRef.GetID(), models.AuditActionSecretMigrate).Error)
		require.NotEmpty(t, migrated.NewFingerprint)
		require.Equal(t, migrated.NewFingerprint, migrated.OldFingerprint)
	})
}

// A value is sealed before the trail loses its plain hash: when sealing is
// rolled back, the trail keeps it too.
func (ts *SettingsTestSuite) TestBlankUnkeyedFingerprints_WaitsForTheSealedCopy() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		ref, val := f.store(a.owner, t, fincraKey("plain"), "one")
		audit := f.audit(t, ref, models.AuditActionCreate, false, "", secrets.PlainFingerprint("one"))
		repo := repository.NewSettingAuditRepository(f.ctx, f.pool, f.svc.WorkManager())

		changed, err := repo.BlankUnkeyedFingerprints(f.system, ref.GetID())
		require.NoError(t, err)
		require.Zero(t, changed)
		require.NotEmpty(t, f.fingerprints(t, audit)[1])

		require.NoError(t, f.pool.DB(f.system, false).Transaction(func(tx *gorm.DB) error {
			return tx.Model(&models.SettingVal{}).Where("id = ?", val.GetID()).
				UpdateColumns(map[string]any{"secret": true, "detail": ""}).Error
		}))
		changed, err = repo.BlankUnkeyedFingerprints(f.system, ref.GetID())
		require.NoError(t, err)
		require.EqualValues(t, 1, changed)
		require.Empty(t, f.fingerprints(t, audit)[1])
	})
}

// A deleted value still in plain text keeps the setting's trail as it is,
// until that value is cleared too.
func (ts *SettingsTestSuite) TestBlankUnkeyedFingerprints_WaitsForDeletedPlainValues() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		ref, val := f.store(a.owner, t, fincraKey("gone"), "one")
		audit := f.audit(t, ref, models.AuditActionCreate, false, "", secrets.PlainFingerprint("one"))
		require.NoError(t, f.pool.DB(f.system, false).Delete(&models.SettingVal{}, "id = ?", val.GetID()).Error)
		repo := repository.NewSettingAuditRepository(f.ctx, f.pool, f.svc.WorkManager())

		changed, err := repo.BlankUnkeyedFingerprints(f.system, ref.GetID())
		require.NoError(t, err)
		require.Zero(t, changed)
		require.NotEmpty(t, f.fingerprints(t, audit)[1])

		require.NoError(t, f.pool.DB(f.system, false).Unscoped().Model(&models.SettingVal{}).
			Where("id = ?", val.GetID()).UpdateColumn("detail", "").Error)
		changed, err = repo.BlankUnkeyedFingerprints(f.system, ref.GetID())
		require.NoError(t, err)
		require.EqualValues(t, 1, changed)
		require.Empty(t, f.fingerprints(t, audit)[1])
	})
}

// A match that names a setting takes only that one: settings sharing its
// module and object but not its name are left as they are.
func (ts *SettingsTestSuite) TestSecretMigration_AMatchWithANameTakesOnlyThatSetting() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		_, named := f.store(a.owner, t, fincraKey(" Token "), "named-credential")
		_, other := f.store(a.owner, t, fincraKey("route"), "other-value")

		result, err := f.runFor(f.ctx, ts.FreshKeyRing(),
			[]business.SettingMatch{{Module: "fincra", Object: "fincra", Name: "token"}})
		require.NoError(t, err)
		require.Empty(t, result.Failed)
		require.Equal(t, 1, result.Sealed)
		require.True(t, f.raw(t, named).Secret)
		require.Empty(t, f.raw(t, named).Detail)
		require.False(t, f.raw(t, other).Secret)
		require.Equal(t, "other-value", f.raw(t, other).Detail)
	})
}

// Replacing or deleting a credential still in plain text records no
// fingerprint of the old value, and deleting it leaves no value behind.
func (ts *SettingsTestSuite) TestPlainCredential_ReplaceAndDeleteLeaveNoTrace() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := ts.migrationFixture(t, dep)
		a := ts.seedPartition(f.ctx, f.svc)
		nb := ts.NewBusiness(f.ctx, f.svc, ts.FreshKeyRing())
		replacedRef, replaced := f.store(a.owner, t, fincraKey("replaced"), "old-credential")
		deletedRef, deleted := f.store(a.owner, t, fincraKey("deleted"), "old-credential")
		ordinaryRef, ordinary := f.store(a.owner, t, smtpHostKey(), "old-host")

		_, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: fincraKey("replaced"), Value: "new-credential"})
		require.NoError(t, err)
		_, err = nb.Delete(a.owner, &settingsv1.DeleteRequest{Key: fincraKey("deleted")})
		require.NoError(t, err)
		_, err = nb.Delete(a.owner, &settingsv1.DeleteRequest{Key: smtpHostKey()})
		require.NoError(t, err)

		audits := repository.NewSettingAuditRepository(f.ctx, f.pool, f.svc.WorkManager())
		last := func(ref *models.SettingRef) models.SettingAudit {
			rows, auditErr := audits.GetByRef(f.system, ref.GetID())
			require.NoError(t, auditErr)
			require.Len(t, rows, 1)
			return rows[0]
		}
		replace := last(replacedRef)
		require.True(t, replace.Secret)
		require.Empty(t, replace.OldFingerprint)
		require.NotEmpty(t, replace.NewFingerprint)
		require.NotEqual(t, secrets.PlainFingerprint("new-credential"), replace.NewFingerprint)
		require.Empty(t, f.raw(t, replaced).Detail)

		removal := last(deletedRef)
		require.True(t, removal.Secret)
		require.Empty(t, removal.OldFingerprint)
		row := f.raw(t, deleted)
		require.True(t, row.DeletedAt.Valid)
		require.Empty(t, row.Detail, "the credential goes with the setting")

		require.Equal(t, secrets.PlainFingerprint("old-host"), last(ordinaryRef).OldFingerprint)
		require.Equal(t, "old-host", f.raw(t, ordinary).Detail, "ordinary settings keep their deleted value")
	})
}
