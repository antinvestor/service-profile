package business_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/business"
	"github.com/antinvestor/service-profile/apps/settings/service/models"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
	"github.com/antinvestor/service-profile/apps/settings/tests"
)

const fincraCredential = `{"X-FINCRA_SECRET_KEY":"sk_live_do_not_leak","X-FINCRA_WEBHOOK_SECRET":"whsec_do_not_leak"}`

// partitionActors are the callers of one partition: an owner, a member, the
// granted consumer service account and another service account.
type partitionActors struct {
	tenantID, partitionID string
	owner, member         context.Context
	consumer, otherSA     context.Context
}

func (ts *SettingsTestSuite) seedPartition(ctx context.Context, svc *frame.Service) partitionActors {
	a := partitionActors{tenantID: util.IDString(), partitionID: util.IDString()}
	ownerID, memberID, consumerID, otherID := util.IDString(), util.IDString(), util.IDString(), util.IDString()

	for _, id := range []string{ownerID, memberID} {
		ts.SeedTenantAccess(ctx, svc, a.tenantID, a.partitionID, id)
	}
	ts.SeedTenantRole(ctx, svc, a.tenantID, a.partitionID, ownerID, authz.RoleOwner)
	ts.SeedTenantRole(ctx, svc, a.tenantID, a.partitionID, memberID, authz.RoleMember)

	// The consumer holds setting_view and setting_secret_read, as tenancy
	// grants the Fincra integration; the other account only setting_view.
	ts.SeedServiceAccountPermission(ctx, svc, a.tenantID, a.partitionID, consumerID, authz.PermissionSettingView)
	ts.SeedServiceAccountPermission(ctx, svc, a.tenantID, a.partitionID, consumerID, authz.PermissionSettingSecretRead)
	ts.SeedServiceAccountPermission(ctx, svc, a.tenantID, a.partitionID, otherID, authz.PermissionSettingView)

	a.owner = ts.WithLogin(ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, ownerID), time.Second)
	a.member = ts.WithLogin(ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, memberID), time.Second)
	a.consumer = ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, consumerID)
	a.otherSA = ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, otherID)
	return a
}

func fincraKey(name string) *settingsv1.Setting {
	return &settingsv1.Setting{Module: "Fincra", Object: "Fincra", ObjectId: "Default", Name: name}
}

func requireCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, connect.CodeOf(err), "unexpected error: %v", err)
}

func (ts *SettingsTestSuite) valRepo(ctx context.Context, svc *frame.Service) repository.SettingValRepository {
	return repository.NewSettingValRepository(ctx,
		svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName), svc.WorkManager())
}

// storePlain writes a row as a consumer stored it before its key was sensitive.
func (ts *SettingsTestSuite) storePlain(
	ctx context.Context, t *testing.T, svc *frame.Service, key *settingsv1.Setting, value string,
) {
	t.Helper()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	ref := &models.SettingRef{
		Module: key.GetModule(), Object: key.GetObject(), ObjectID: key.GetObjectId(),
		Language: key.GetLang(), Name: key.GetName(),
	}
	require.NoError(t, repository.NewReferenceRepository(ctx, dbPool, svc.WorkManager()).Create(ctx, ref))
	require.NoError(t, ts.valRepo(ctx, svc).Create(ctx, &models.SettingVal{Ref: ref.GetID(), Detail: value}))
}

// TestSecret_RoundTripIsEncryptedAtRestAndWriteOnly: the owner writes a
// secret, the row holds only ciphertext, Get/List/Set return a fingerprint
// and never the value, and the granted consumer resolves the plaintext.
func (ts *SettingsTestSuite) TestSecret_RoundTripIsEncryptedAtRestAndWriteOnly() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		nb := ts.NewBusiness(ctx, svc, ts.FreshKeyRing())
		a := ts.seedPartition(ctx, svc)
		key := fincraKey("tenant:" + a.tenantID)

		set, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: key, Value: fincraCredential, Secret: true})
		require.NoError(t, err)
		require.True(t, set.GetData().GetSecret())
		require.Empty(t, set.GetData().GetValue(), "Set must not echo a secret")
		require.Len(t, set.GetData().GetFingerprint(), secrets.FingerprintLength)

		stored, err := ts.valRepo(ctx, svc).GetByID(a.owner, set.GetData().GetId())
		require.NoError(t, err)
		require.True(t, stored.Secret)
		require.Empty(t, stored.Detail, "a secret is never stored in plaintext")
		require.NotEmpty(t, stored.Ciphertext)
		require.NotContains(t, string(stored.Ciphertext), "do_not_leak")

		got, err := nb.Get(a.owner, &settingsv1.GetRequest{Key: key})
		require.NoError(t, err)
		require.Empty(t, got.GetData().GetValue())
		require.True(t, got.GetData().GetSecret())
		require.Equal(t, set.GetData().GetFingerprint(), got.GetData().GetFingerprint())

		listed, err := nb.List(a.owner, &settingsv1.ListRequest{Key: &settingsv1.Setting{Module: "Fincra"}})
		require.NoError(t, err)
		require.Len(t, listed, 1)
		require.Empty(t, listed[0].GetValue())
		require.Equal(t, set.GetData().GetFingerprint(), listed[0].GetFingerprint())

		resolved, err := nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: key})
		require.NoError(t, err)
		require.JSONEq(t, fincraCredential, resolved.GetData().GetValue())

		// Replacing the value keeps it secret even without the flag.
		updated, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: key, Value: `{"X-FINCRA_SECRET_KEY":"sk_2"}`})
		require.NoError(t, err)
		require.True(t, updated.GetData().GetSecret())
		require.Empty(t, updated.GetData().GetValue())
		require.NotEqual(t, set.GetData().GetFingerprint(), updated.GetData().GetFingerprint())

		resolved, err = nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: key})
		require.NoError(t, err)
		require.JSONEq(t, `{"X-FINCRA_SECRET_KEY":"sk_2"}`, resolved.GetData().GetValue())

		// ResolveSecret matches the key exactly: no wildcard on the name.
		_, err = nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{
			Key: &settingsv1.Setting{Module: "Fincra", Object: "Fincra", ObjectId: "Default", Name: "tenant"},
		})
		requireCode(t, err, connect.CodeNotFound)
		_, err = nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{
			Key: &settingsv1.Setting{Module: "Fincra", Name: key.GetName()},
		})
		requireCode(t, err, connect.CodeNotFound)
	})
}

// TestSecret_WrongTenantCannotDecrypt: a sealed value is bound to its tenant,
// partition and key; another tenant's data key, or the same ciphertext under
// another address, does not open it.
func (ts *SettingsTestSuite) TestSecret_WrongTenantCannotDecrypt() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		ring := ts.FreshKeyRing()
		nb := ts.NewBusiness(ctx, svc, ring)
		box := ts.NewBox(ctx, svc, ring)
		a := ts.seedPartition(ctx, svc)
		b := ts.seedPartition(ctx, svc)

		keyA := fincraKey("tenant:a")
		setA, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: keyA, Value: fincraCredential, Secret: true})
		require.NoError(t, err)
		// Tenant B gets a data key of its own.
		setB, err := nb.Set(b.owner, &settingsv1.SetRequest{Key: fincraKey("tenant:b"), Value: "b", Secret: true})
		require.NoError(t, err)

		// RLS: tenant B cannot even see tenant A's row.
		_, err = ts.valRepo(ctx, svc).GetByID(b.owner, setA.GetData().GetId())
		require.Error(t, err)
		_, err = nb.ResolveSecret(b.consumer, &settingsv1.ResolveSecretRequest{Key: keyA})
		requireCode(t, err, connect.CodeNotFound)

		stored, err := ts.valRepo(ctx, svc).GetByID(a.owner, setA.GetData().GetId())
		require.NoError(t, err)
		storedB, err := ts.valRepo(ctx, svc).GetByID(b.owner, setB.GetData().GetId())
		require.NoError(t, err)
		ref := &models.SettingRef{Module: "Fincra", Object: "Fincra", ObjectID: "Default", Name: "tenant:a"}

		plain, err := box.Open(a.owner, stored, ref)
		require.NoError(t, err)
		require.JSONEq(t, fincraCredential, plain)

		// The same row presented as tenant B's: B's data key does not open it.
		moved := *stored
		moved.TenantID, moved.PartitionID, moved.KeyID = b.tenantID, b.partitionID, storedB.KeyID
		_, err = box.Open(b.owner, &moved, ref)
		require.Error(t, err)

		// Same tenant, another partition or key name: the AAD does not match.
		otherPartition := *stored
		otherPartition.PartitionID = util.IDString()
		_, err = box.Open(a.owner, &otherPartition, ref)
		require.Error(t, err)
		otherName := *ref
		otherName.Name = "tenant:other"
		_, err = box.Open(a.owner, stored, &otherName)
		require.Error(t, err)
	})
}

// TestSecret_KeyRotation: after the KEK rotates, values written under the old
// key still resolve, the next write rewraps the tenant's key under the new
// KEK, the setup step rewraps the rest, and then the old KEK can be dropped.
func (ts *SettingsTestSuite) TestSecret_KeyRotation() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		keyRepo := repository.NewTenantKeyRepository(ctx, dbPool, svc.WorkManager())
		a := ts.seedPartition(ctx, svc)
		b := ts.seedPartition(ctx, svc)

		k1 := tests.RandomKEK(t)
		before := ts.NewBusiness(ctx, svc, ts.KeyRingFor("k1", k1, ""))
		for _, p := range []partitionActors{a, b} {
			_, err := before.Set(
				p.owner,
				&settingsv1.SetRequest{Key: fincraKey("c"), Value: "v-" + p.tenantID, Secret: true},
			)
			require.NoError(t, err)
		}

		k2 := tests.RandomKEK(t)
		rotated := ts.KeyRingFor("k2", k2, "k1:"+k1)
		after := ts.NewBusiness(ctx, svc, rotated)

		resolved, err := after.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: fincraKey("c")})
		require.NoError(t, err, "a value written under the previous KEK still resolves")
		require.Equal(t, "v-"+a.tenantID, resolved.GetData().GetValue())

		kekOf := func(tenantID string) string {
			key, getErr := keyRepo.GetByTenant(tenancy.WithFrameworkMigration(ctx), tenantID)
			require.NoError(t, getErr)
			return key.KEKID
		}
		require.Equal(t, "k1", kekOf(a.tenantID), "reads do not rewrap")

		_, err = after.Set(a.owner, &settingsv1.SetRequest{Key: fincraKey("c2"), Value: "new", Secret: true})
		require.NoError(t, err)
		require.Equal(t, "k2", kekOf(a.tenantID), "a write rewraps the tenant's key under the active KEK")
		require.Equal(t, "k1", kekOf(b.tenantID))

		migrator := business.NewSecretMigrator(
			repository.NewReferenceRepository(ctx, dbPool, svc.WorkManager()),
			ts.valRepo(ctx, svc), repository.NewSettingAuditRepository(ctx, dbPool, svc.WorkManager()),
			ts.NewBox(ctx, svc, rotated), business.SensitiveSettings())
		result, err := migrator.Run(ctx)
		require.NoError(t, err)
		require.Equal(t, 1, result.KeysRewrapped)
		require.Equal(t, "k2", kekOf(b.tenantID))

		// k1 retired: everything still resolves under k2 alone.
		onlyK2 := ts.NewBusiness(ctx, svc, ts.KeyRingFor("k2", k2, ""))
		for _, p := range []partitionActors{a, b} {
			got, resolveErr := onlyK2.ResolveSecret(p.consumer, &settingsv1.ResolveSecretRequest{Key: fincraKey("c")})
			require.NoError(t, resolveErr)
			require.Equal(t, "v-"+p.tenantID, got.GetData().GetValue())
		}

		// A ring that never held k2 cannot unwrap anything.
		stranger := ts.NewBusiness(ctx, svc, ts.KeyRingFor("k3", tests.RandomKEK(t), "k1:"+k1))
		_, err = stranger.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: fincraKey("c")})
		requireCode(t, err, connect.CodeInternal)
	})
}

// TestSecret_AccessMatrix: members cannot read, list, replace or delete a
// secret; only the service account granted setting_secret_read resolves it,
// not the owner and not another service account.
func (ts *SettingsTestSuite) TestSecret_AccessMatrix() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		nb := ts.NewBusiness(ctx, svc, ts.FreshKeyRing())
		a := ts.seedPartition(ctx, svc)
		key := fincraKey("tenant:" + a.tenantID)
		plainKey := &settingsv1.Setting{Module: "app_notes", Object: "Fincra", ObjectId: "Default", Name: "note"}

		_, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: key, Value: fincraCredential, Secret: true})
		require.NoError(t, err)
		_, err = nb.Set(a.member, &settingsv1.SetRequest{Key: plainKey, Value: "plain"})
		require.NoError(t, err, "members keep writing non-secret settings")

		cases := []struct {
			name string
			call func() error
			want connect.Code
		}{
			{"member Get", func() error {
				_, e := nb.Get(a.member, &settingsv1.GetRequest{Key: key})
				return e
			}, connect.CodePermissionDenied},
			{"member Set secret flag", func() error {
				_, e := nb.Set(a.member, &settingsv1.SetRequest{Key: fincraKey("new"), Value: "x", Secret: true})
				return e
			}, connect.CodePermissionDenied},
			{"member replaces a secret", func() error {
				_, e := nb.Set(a.member, &settingsv1.SetRequest{Key: key, Value: "attacker"})
				return e
			}, connect.CodePermissionDenied},
			{"member Delete", func() error {
				_, e := nb.Delete(a.member, &settingsv1.DeleteRequest{Key: key})
				return e
			}, connect.CodePermissionDenied},
			{"member ResolveSecret", func() error {
				_, e := nb.ResolveSecret(a.member, &settingsv1.ResolveSecretRequest{Key: key})
				return e
			}, connect.CodePermissionDenied},
			{"owner ResolveSecret", func() error {
				_, e := nb.ResolveSecret(a.owner, &settingsv1.ResolveSecretRequest{Key: key})
				return e
			}, connect.CodePermissionDenied},
			{"ungranted service account ResolveSecret", func() error {
				_, e := nb.ResolveSecret(a.otherSA, &settingsv1.ResolveSecretRequest{Key: key})
				return e
			}, connect.CodePermissionDenied},
			{"ungranted service account Get", func() error {
				_, e := nb.Get(a.otherSA, &settingsv1.GetRequest{Key: key})
				return e
			}, connect.CodePermissionDenied},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				requireCode(t, tc.call(), tc.want)
			})
		}

		listed, err := nb.List(a.member, &settingsv1.ListRequest{Key: &settingsv1.Setting{}})
		require.NoError(t, err)
		require.Len(t, listed, 1, "members list non-secret settings only")
		require.Equal(t, "plain", listed[0].GetValue())

		got, err := nb.Get(a.member, &settingsv1.GetRequest{Key: plainKey})
		require.NoError(t, err)
		require.Equal(t, "plain", got.GetData().GetValue(), "non-secret read rules are unchanged")

		// The member's failed replace left the secret intact.
		resolved, err := nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: key})
		require.NoError(t, err)
		require.JSONEq(t, fincraCredential, resolved.GetData().GetValue())

		_, err = nb.Delete(a.owner, &settingsv1.DeleteRequest{Key: key})
		require.NoError(t, err, "the owner deletes a secret")
		_, err = nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: key})
		requireCode(t, err, connect.CodeNotFound)
	})
}

// TestSecret_WritesNeedAFreshLogin: storing, replacing or deleting a secret
// needs a login from the last five minutes (design §6); non-secret writes do
// not, a caller without secret permission is still denied, and service
// accounts are exempt.
func (ts *SettingsTestSuite) TestSecret_WritesNeedAFreshLogin() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		nb := ts.NewBusiness(ctx, svc, ts.FreshKeyRing())
		a := ts.seedPartition(ctx, svc)
		key := fincraKey("tenant:" + a.tenantID)
		plainKey := &settingsv1.Setting{Module: "app_notes", Object: "Fincra", ObjectId: "Default", Name: "note"}
		_, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: key, Value: fincraCredential, Secret: true})
		require.NoError(t, err)
		_, err = nb.Set(a.owner, &settingsv1.SetRequest{Key: plainKey, Value: "plain"})
		require.NoError(t, err)

		ownerClaims := security.ClaimsFromContext(a.owner)
		ownerCtx := ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, ownerClaims.Subject)
		owners := map[string]context.Context{
			"stale login":       ts.WithLogin(ownerCtx, 10*time.Minute),
			"no login time":     ts.WithLogin(ownerCtx, -1),
			"no verified token": ownerCtx,
		}
		for name, owner := range owners {
			t.Run(name, func(t *testing.T) {
				refused := map[string]func() error{
					"store a new secret": func() error {
						_, e := nb.Set(owner, &settingsv1.SetRequest{Key: fincraKey("new"), Value: "x", Secret: true})
						return e
					},
					"replace a secret": func() error {
						_, e := nb.Set(owner, &settingsv1.SetRequest{Key: key, Value: "replaced"})
						return e
					},
					"make a setting secret": func() error {
						_, e := nb.Set(owner, &settingsv1.SetRequest{Key: plainKey, Value: "y", Secret: true})
						return e
					},
					"delete a secret": func() error {
						_, e := nb.Delete(owner, &settingsv1.DeleteRequest{Key: key})
						return e
					},
				}
				for call, do := range refused {
					t.Run(call, func(t *testing.T) {
						callErr := do()
						requireCode(t, callErr, connect.CodeUnauthenticated)
						var cerr *connect.Error
						require.ErrorAs(t, callErr, &cerr)
						require.Equal(t, "fresh login required (max_age=300)", cerr.Message())
					})
				}

				// Non-secret writes are unchanged.
				_, setErr := nb.Set(owner, &settingsv1.SetRequest{Key: plainKey, Value: "plain " + name})
				require.NoError(t, setErr)
			})
		}

		// Nothing refused changed the secret.
		resolved, err := nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: key})
		require.NoError(t, err)
		require.JSONEq(t, fincraCredential, resolved.GetData().GetValue())
		notStored, err := nb.Get(a.owner, &settingsv1.GetRequest{Key: fincraKey("new")})
		require.NoError(t, err)
		require.Empty(t, notStored.GetData().GetId(), "a refused secret is not stored")

		// A member with a stale login is denied, not asked to sign in again.
		memberClaims := security.ClaimsFromContext(a.member)
		staleMember := ts.WithLogin(ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, memberClaims.Subject), time.Hour)
		_, err = nb.Set(staleMember, &settingsv1.SetRequest{Key: key, Value: "attacker"})
		requireCode(t, err, connect.CodePermissionDenied)

		// A service account holding setting_secret_manage needs no login.
		botID := util.IDString()
		ts.SeedServiceAccountPermission(ctx, svc, a.tenantID, a.partitionID, botID, authz.PermissionSettingSecretManage)
		bot := ts.WithServiceAccountToken(ts.WithAuthClaims(ctx, a.tenantID, a.partitionID, botID))
		_, err = nb.Set(bot, &settingsv1.SetRequest{Key: key, Value: `{"rotated":true}`})
		require.NoError(t, err)
		_, err = nb.Delete(bot, &settingsv1.DeleteRequest{Key: key})
		require.NoError(t, err)
	})
}

func auditRows(ctx context.Context, t *testing.T, svc *frame.Service) []map[string]any {
	t.Helper()
	var rows []map[string]any
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	require.NoError(t, dbPool.DB(ctx, true).Table("setting_audits").Order("id").Find(&rows).Error)
	return rows
}

func requireNoValues(t *testing.T, rows []map[string]any, values ...string) {
	t.Helper()
	encoded, err := json.Marshal(rows)
	require.NoError(t, err)
	for _, v := range values {
		require.NotContains(t, string(encoded), v, "the audit must never hold a value")
	}
}

// TestSecret_AuditRecordsEveryChangeWithoutValues: create, update, secret
// read and delete each write an audit row with the actor and fingerprints,
// for secret and plaintext settings alike, and no row holds a value.
func (ts *SettingsTestSuite) TestSecret_AuditRecordsEveryChangeWithoutValues() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		nb := ts.NewBusiness(ctx, svc, ts.FreshKeyRing())
		a := ts.seedPartition(ctx, svc)
		key := fincraKey("tenant:" + a.tenantID)
		plainKey := &settingsv1.Setting{Module: "Listings", Name: "theme"}

		created, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: key, Value: fincraCredential, Secret: true})
		require.NoError(t, err)
		updated, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: key, Value: "second_do_not_leak"})
		require.NoError(t, err)
		_, err = nb.ResolveSecret(a.consumer, &settingsv1.ResolveSecretRequest{Key: key})
		require.NoError(t, err)
		_, err = nb.Delete(a.owner, &settingsv1.DeleteRequest{Key: key})
		require.NoError(t, err)
		_, err = nb.Set(a.member, &settingsv1.SetRequest{Key: plainKey, Value: "dark_do_not_leak"})
		require.NoError(t, err)

		rows := auditRows(a.owner, t, svc)
		require.Len(t, rows, 5)
		requireNoValues(t, rows, "do_not_leak", "sk_live", "whsec")
		_, hasDetail := rows[0]["detail"]
		require.False(t, hasDetail, "the legacy detail column is dropped")

		cf, uf := created.GetData().GetFingerprint(), updated.GetData().GetFingerprint()
		want := []struct{ action, oldFP, newFP string }{
			{models.AuditActionCreate, "", cf},
			{models.AuditActionUpdate, cf, uf},
			{models.AuditActionSecretRead, uf, uf},
			{models.AuditActionDelete, uf, ""},
			{models.AuditActionCreate, "", secrets.PlainFingerprint("dark_do_not_leak")},
		}
		for i, w := range want {
			require.Equal(t, w.action, rows[i]["action"], "row %d", i)
			require.Equal(t, w.oldFP, rows[i]["old_fingerprint"], "row %d", i)
			require.Equal(t, w.newFP, rows[i]["new_fingerprint"], "row %d", i)
			require.NotEmpty(t, rows[i]["created_at"], "row %d", i)
		}
		require.Equal(t, "tenant:"+a.tenantID, rows[0]["name"])
		require.Equal(t, rows[0]["actor"], rows[1]["actor"], "the owner made both changes")
		require.NotEqual(t, rows[0]["actor"], rows[2]["actor"], "the consumer read it")
		require.NotEqual(t, "system", rows[2]["actor"])
	})
}

// TestSecretMigration_SealsKnownCredentialsIdempotently: plaintext values
// under the known credential keys are sealed in place with one audit row
// each; other settings are untouched; a second run does nothing.
func (ts *SettingsTestSuite) TestSecretMigration_SealsKnownCredentialsIdempotently() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		ring := ts.FreshKeyRing()
		nb := ts.NewBusiness(ctx, svc, ring)
		a := ts.seedPartition(ctx, svc)
		b := ts.seedPartition(ctx, svc)

		// Plaintext credentials as consumers stored them before this change.
		legacy := map[*settingsv1.Setting]partitionActors{
			fincraKey("tenant:" + a.tenantID): a,
			fincraKey("tenant:" + b.tenantID): b,
			{Module: "WhatsApp", Object: "WhatsApp", ObjectId: "notification.whatsapp", Name: "route-1"}: a,
			{Module: "fincra", Object: "Other", Name: "another-address"}:                                 b,
			{Module: "notification", Object: "smtp_password", ObjectId: "default", Name: "notification"}: a,
		}
		for key, p := range legacy {
			ts.storePlain(p.owner, t, svc, key, fmt.Sprintf(`{"secret":"plain_%s"}`, key.GetName()))
		}
		notCredential := &settingsv1.Setting{
			Module: "notification", Object: "smtp_host", ObjectId: "default", Name: "notification",
		}
		_, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: notCredential, Value: "stays_plain"})
		require.NoError(t, err)
		auditsBefore := len(auditRows(tenancy.WithFrameworkMigration(ctx), t, svc))

		dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		migrator := business.NewSecretMigrator(
			repository.NewReferenceRepository(ctx, dbPool, svc.WorkManager()),
			ts.valRepo(ctx, svc), repository.NewSettingAuditRepository(ctx, dbPool, svc.WorkManager()),
			ts.NewBox(ctx, svc, ring), business.SensitiveSettings())

		first, err := migrator.Run(ctx)
		require.NoError(t, err)
		require.Equal(t, len(legacy), first.Sealed)

		second, err := migrator.Run(ctx)
		require.NoError(t, err)
		require.Equal(t, 0, second.Sealed, "a re-run seals nothing")

		all := auditRows(tenancy.WithFrameworkMigration(ctx), t, svc)
		migrated := all[auditsBefore:]
		require.Len(t, migrated, len(legacy), "one audit row per sealed setting, none on the re-run")
		requireNoValues(t, migrated, "plain_")
		for _, row := range migrated {
			require.Equal(t, models.AuditActionSecretMigrate, row["action"])
			require.Equal(t, business.SecretMigrationActor, row["actor"])
			require.Equal(t, true, row["secret"])
			require.NotEmpty(t, row["new_fingerprint"])
			require.Equal(t, row["new_fingerprint"], row["old_fingerprint"],
				"the value is unchanged; no unkeyed hash of a credential is stored")
		}

		for key, p := range legacy {
			got, getErr := nb.Get(p.owner, &settingsv1.GetRequest{Key: key})
			require.NoError(t, getErr)
			require.True(t, got.GetData().GetSecret(), "%s is secret now", key.GetName())
			require.Empty(t, got.GetData().GetValue())

			_, getErr = nb.Get(p.member, &settingsv1.GetRequest{Key: key})
			requireCode(t, getErr, connect.CodePermissionDenied)

			resolved, resolveErr := nb.ResolveSecret(p.consumer, &settingsv1.ResolveSecretRequest{Key: key})
			require.NoError(t, resolveErr)
			require.JSONEq(t, fmt.Sprintf(`{"secret":"plain_%s"}`, key.GetName()), resolved.GetData().GetValue())
		}

		untouched, err := nb.Get(a.member, &settingsv1.GetRequest{Key: notCredential})
		require.NoError(t, err)
		require.False(t, untouched.GetData().GetSecret())
		require.Equal(t, "stays_plain", untouched.GetData().GetValue())

		var plaintextLeft int64
		require.NoError(t, dbPool.DB(tenancy.WithFrameworkMigration(ctx), true).Table("setting_vals").
			Where("detail LIKE ?", "%\"plain_%").Count(&plaintextLeft).Error)
		require.Zero(t, plaintextLeft, "no credential is left in plaintext")
	})
}

// TestGet_ReferenceWithoutValue is the regression test for Get indexing an
// empty value list: a reference without a value reads as an empty setting.
func (ts *SettingsTestSuite) TestGet_ReferenceWithoutValue() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		nb, refRepo, _ := ts.getSettingBusiness(ctx, svc)

		ref := &models.SettingRef{Module: "Orphans", Name: "no.value." + strings.ToLower(util.IDString())}
		require.NoError(t, refRepo.Create(ctx, ref))

		var resp *settingsv1.GetResponse
		var err error
		require.NotPanics(t, func() {
			resp, err = nb.Get(ctx, &settingsv1.GetRequest{Key: &settingsv1.Setting{Module: "Orphans", Name: ref.Name}})
		})
		require.NoError(t, err)
		require.Empty(t, resp.GetData().GetId())
		require.Empty(t, resp.GetData().GetValue())
	})
}

// TestSecret_PartitionsOfOneTenantShareTheDataKey: a tenant has one data key
// for all its partitions (reached through a tenant-wide scope despite RLS
// being per partition), while each partition still sees only its own rows.
func (ts *SettingsTestSuite) TestSecret_PartitionsOfOneTenantShareTheDataKey() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		nb := ts.NewBusiness(ctx, svc, ts.FreshKeyRing())
		a := ts.seedPartition(ctx, svc)

		// A second partition of the same tenant, with its own owner and consumer.
		second := partitionActors{tenantID: a.tenantID, partitionID: util.IDString()}
		ownerID, consumerID := util.IDString(), util.IDString()
		ts.SeedTenantAccess(ctx, svc, second.tenantID, second.partitionID, ownerID)
		ts.SeedTenantRole(ctx, svc, second.tenantID, second.partitionID, ownerID, authz.RoleOwner)
		ts.SeedServiceAccountPermission(ctx, svc, second.tenantID, second.partitionID, consumerID,
			authz.PermissionSettingSecretRead)
		second.owner = ts.WithLogin(ts.WithAuthClaims(ctx, second.tenantID, second.partitionID, ownerID), time.Second)
		second.consumer = ts.WithAuthClaims(ctx, second.tenantID, second.partitionID, consumerID)

		setA, err := nb.Set(a.owner, &settingsv1.SetRequest{Key: fincraKey("p"), Value: "in-a", Secret: true})
		require.NoError(t, err)
		setB, err := nb.Set(second.owner, &settingsv1.SetRequest{Key: fincraKey("p"), Value: "in-b", Secret: true})
		require.NoError(t, err, "the second partition reuses the tenant's data key")

		valA, err := ts.valRepo(ctx, svc).GetByID(a.owner, setA.GetData().GetId())
		require.NoError(t, err)
		valB, err := ts.valRepo(ctx, svc).GetByID(second.owner, setB.GetData().GetId())
		require.NoError(t, err)
		require.Equal(t, valA.KeyID, valB.KeyID, "one data key per tenant")

		var keys int64
		dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		require.NoError(t, dbPool.DB(tenancy.WithFrameworkMigration(ctx), true).Table("tenant_keys").
			Where("tenant = ?", a.tenantID).Count(&keys).Error)
		require.Equal(t, int64(1), keys)

		for _, tc := range []struct {
			who  context.Context
			want string
		}{{a.consumer, "in-a"}, {second.consumer, "in-b"}} {
			got, resolveErr := nb.ResolveSecret(tc.who, &settingsv1.ResolveSecretRequest{Key: fincraKey("p")})
			require.NoError(t, resolveErr)
			require.Equal(t, tc.want, got.GetData().GetValue(), "each partition resolves its own row")
		}
		_, err = ts.valRepo(ctx, svc).GetByID(second.owner, setA.GetData().GetId())
		require.Error(t, err, "RLS still hides another partition's row")
	})
}

// TestAudit_FailedAuditLeavesNoChange: the value write and its audit row are
// one transaction, so a change whose audit row cannot be written is not
// stored. The audit row is made to fail on its own column (an action longer
// than varchar(20)); the value and actor are valid.
func (ts *SettingsTestSuite) TestAudit_FailedAuditLeavesNoChange() {
	ts.WithTestDependancies(ts.T(), func(t *testing.T, depOpt *definition.DependencyOption) {
		ctx, svc := ts.CreateService(t, depOpt)
		dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		refRepo := repository.NewReferenceRepository(ctx, dbPool, svc.WorkManager())
		valRepo := ts.valRepo(ctx, svc)
		caller := ts.WithAuthClaims(ctx, util.IDString(), util.IDString(), util.IDString())

		ref := &models.SettingRef{Module: "Listings", Name: "audit.atomic"}
		require.NoError(t, refRepo.Create(caller, ref))
		badAudit := func() *models.SettingAudit {
			return &models.SettingAudit{Ref: ref.GetID(), Action: strings.Repeat("x", 30), Actor: "a"}
		}
		goodAudit := func(action string) *models.SettingAudit {
			return &models.SettingAudit{Ref: ref.GetID(), Action: action, Actor: "a"}
		}

		val := &models.SettingVal{Ref: ref.GetID(), Detail: "v1"}
		val.GenID(caller)
		require.Error(t, valRepo.CreateAudited(caller, val, badAudit()))
		vals, err := valRepo.GetByRef(caller, ref.GetID())
		require.NoError(t, err)
		require.Empty(t, vals, "the unaudited create was rolled back")

		val = &models.SettingVal{Ref: ref.GetID(), Detail: "v1"}
		val.GenID(caller)
		require.NoError(t, valRepo.CreateAudited(caller, val, goodAudit(models.AuditActionCreate)))

		stored, err := valRepo.GetByID(caller, val.GetID())
		require.NoError(t, err)
		stored.Detail = "v2"
		require.Error(t, valRepo.UpdateAudited(caller, stored, badAudit()))
		after, err := valRepo.GetByID(caller, val.GetID())
		require.NoError(t, err)
		require.Equal(t, "v1", after.Detail, "the unaudited update was rolled back")
		require.Equal(t, uint(1), after.GetVersion())

		require.Error(t, valRepo.DeleteAudited(caller, after, ref, badAudit(), true))
		after, err = valRepo.GetByID(caller, val.GetID())
		require.NoError(t, err, "the unaudited delete was rolled back")
		require.Equal(t, "v1", after.Detail, "and so was clearing its value")
		_, err = refRepo.GetByID(caller, ref.GetID())
		require.NoError(t, err)

		require.NoError(t, valRepo.DeleteAudited(caller, after, ref, goodAudit(models.AuditActionDelete), false))
		_, err = valRepo.GetByID(caller, val.GetID())
		require.Error(t, err, "an audited delete removes the value")
	})
}
