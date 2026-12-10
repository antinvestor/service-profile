package tests

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/antinvestor/common/freshlogin"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/frametests/deps/testpostgres"
	"github.com/pitabwire/frame/v3/frametests/rlstest"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"

	aconfig "github.com/antinvestor/service-profile/apps/settings/config"
	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/business"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
	"github.com/antinvestor/service-profile/apps/settings/tests/testketo"
	"github.com/antinvestor/service-profile/internal/rlsadmin"
)

const (
	DefaultRandomStringLength = 8
)

type SettingsBaseTestSuite struct {
	frametests.FrameBaseTestSuite

	ketoReadURI  string
	ketoWriteURI string
}

func initResources(_ context.Context) []definition.TestResource {
	pg := testpostgres.NewWithOpts("service_setting", definition.WithUserName("ant"))

	keto := testketo.NewWithOpts(
		definition.WithDependancies(pg),
		definition.WithEnableLogging(true),
	)

	return []definition.TestResource{pg, keto}
}

func (bs *SettingsBaseTestSuite) SetupSuite() {
	bs.InitResourceFunc = initResources
	bs.FrameBaseTestSuite.SetupSuite()

	ctx := bs.T().Context()

	// Find Keto dependency and extract read/write URIs
	var ketoDep definition.DependancyConn
	for _, res := range bs.Resources() {
		if res.Name() == testketo.ImageName {
			ketoDep = res
			break
		}
	}
	bs.Require().NotNil(ketoDep, "keto dependency should be available")

	// Write API: default port (4467/tcp, first in port list)
	writeURL, err := url.Parse(string(ketoDep.GetDS(ctx)))
	bs.Require().NoError(err)
	bs.ketoWriteURI = writeURL.Host

	// Read API: port 4466/tcp (second in port list)
	readPort, err := ketoDep.PortMapping(ctx, "4466/tcp")
	bs.Require().NoError(err)
	bs.ketoReadURI = fmt.Sprintf("%s:%s", writeURL.Hostname(), readPort)
}

func (bs *SettingsBaseTestSuite) CreateService(
	t *testing.T,
	depOpts *definition.DependencyOption,
) (context.Context, *frame.Service) {
	ctx := t.Context()
	t.Setenv("OTEL_TRACES_EXPORTER", "none")
	cfg, err := config.FromEnv[aconfig.SettingsConfig]()
	require.NoError(t, err)

	cfg.LogLevel = "debug"
	cfg.RunServiceSecurely = false
	cfg.DatabaseMigrate = true
	cfg.ServerPort = ""

	res := depOpts.ByIsDatabase(ctx)
	testDS, cleanup, err0 := res.GetRandomisedDS(t.Context(), depOpts.Prefix())
	require.NoError(t, err0)

	t.Cleanup(func() {
		cleanup(t.Context())
	})

	cfg.DatabasePrimaryURL = []string{testDS.String()}
	cfg.DatabaseReplicaURL = []string{testDS.String()}

	// Configure real Keto authoriser URIs
	cfg.AuthorizationServiceReadURI = bs.ketoReadURI
	cfg.AuthorizationServiceWriteURI = bs.ketoWriteURI

	// Drop application queries to an unprivileged role so Postgres RLS
	// is actually enforced (the testcontainer user is a superuser which
	// bypasses FORCE ROW LEVEL SECURITY).
	require.NoError(t, rlstest.CreateRole(ctx, testDS.String()))
	rlsProv := rlstest.New()

	ctx, svc := frame.NewServiceWithContext(t.Context(), frame.WithName("settings tests"),
		frame.WithConfig(&cfg),
		frame.WithTenancyProvider(rlsProv),
		frame.WithDatastore(),
		frametests.WithNoopDriver())
	t.Cleanup(func() { svc.Stop(ctx) })

	svc.Init(ctx)

	err = repository.Migrate(ctx, svc.DatastoreManager(), "../../migrations/0001")
	require.NoError(t, err)

	require.NoError(t, rlstest.GrantAll(ctx, testDS.String()))
	require.NoError(t, rlsadmin.GrantOwnership(ctx, testDS.String()))
	rlsProv.Enable()

	err = svc.Run(ctx, "")
	require.NoError(t, err)

	return ctx, svc
}

// WithAuthClaims adds authentication claims to a context for testing.
func (bs *SettingsBaseTestSuite) WithAuthClaims(
	ctx context.Context,
	tenantID, partitionID, profileID string,
) context.Context {
	claims := &security.AuthenticationClaims{
		TenantID:    tenantID,
		PartitionID: partitionID,
		AccessID:    util.IDString(),
		ContactID:   profileID,
		SessionID:   util.IDString(),
		DeviceID:    "test-device",
	}
	claims.Subject = profileID
	return claims.ClaimsToContext(ctx)
}

// WithLogin records the context's claims as a verified token whose user
// signed in loginAge ago (auth_time); a negative loginAge leaves auth_time
// out. Secret writes need a login from the last five minutes.
func (bs *SettingsBaseTestSuite) WithLogin(ctx context.Context, loginAge time.Duration) context.Context {
	extra := map[string]any{}
	if loginAge >= 0 {
		extra[freshlogin.ClaimAuthTime] = float64(time.Now().Add(-loginAge).Unix())
	}
	return bs.withVerified(ctx, extra)
}

// WithServiceAccountToken records the context's claims as a verified
// service-account token (service_account_id set, no auth_time).
func (bs *SettingsBaseTestSuite) WithServiceAccountToken(ctx context.Context) context.Context {
	return bs.withVerified(ctx, map[string]any{"service_account_id": "sa-" + util.IDString()})
}

func (bs *SettingsBaseTestSuite) withVerified(ctx context.Context, extra map[string]any) context.Context {
	claims := security.ClaimsFromContext(ctx)
	bs.Require().NotNil(claims, "a verified token needs claims on the context")
	verified := *claims
	verified.Ext = make(map[string]any, len(claims.Ext)+len(extra))
	for k, v := range claims.Ext {
		verified.Ext[k] = v
	}
	for k, v := range extra {
		verified.Ext[k] = v
	}
	return security.VerifiedTokenClaimsToContext(ctx, &verified)
}

// SeedTenantAccess writes a tenancy_access member tuple so the profile can pass
// the TenancyAccessChecker (data access layer).
func (bs *SettingsBaseTestSuite) SeedTenantAccess(
	ctx context.Context,
	svc *frame.Service,
	tenantID, partitionID, profileID string,
) {
	auth := svc.SecurityManager().GetAuthorizer(ctx)
	tenancyPath := fmt.Sprintf("%s/%s", tenantID, partitionID)
	err := auth.WriteTuple(ctx, authz.BuildAccessTuple(tenancyPath, profileID))
	bs.Require().NoError(err, "failed to seed tenant access")
}

// SeedTenantRole writes functional permission tuples in the service_setting
// namespace for the given role.
func (bs *SettingsBaseTestSuite) SeedTenantRole(
	ctx context.Context,
	svc *frame.Service,
	tenantID, partitionID, profileID, role string,
) {
	auth := svc.SecurityManager().GetAuthorizer(ctx)
	tenancyPath := fmt.Sprintf("%s/%s", tenantID, partitionID)

	permissions := authz.RolePermissions()[role]
	tuples := make([]security.RelationTuple, 0, 1+len(permissions))

	tuples = append(tuples, security.RelationTuple{
		Object:   security.ObjectRef{Namespace: authz.NamespaceSetting, ID: tenancyPath},
		Relation: role,
		Subject:  security.SubjectRef{Namespace: authz.NamespaceProfileUser, ID: profileID},
	})
	for _, perm := range permissions {
		tuples = append(tuples, security.RelationTuple{
			Object:   security.ObjectRef{Namespace: authz.NamespaceSetting, ID: tenancyPath},
			Relation: authz.GrantedRelation(perm),
			Subject:  security.SubjectRef{Namespace: authz.NamespaceProfileUser, ID: profileID},
		})
	}

	err := auth.WriteTuples(ctx, tuples)
	bs.Require().NoError(err, "failed to seed tenant role")
}

// FreshKeyRing returns a ring with one fresh random active KEK.
func (bs *SettingsBaseTestSuite) FreshKeyRing() *secrets.KeyRing {
	return bs.KeyRingFor("k1", RandomKEK(bs.T()), "")
}

// KeyRingFor builds a ring from configuration-shaped values.
func (bs *SettingsBaseTestSuite) KeyRingFor(activeID, active, previous string) *secrets.KeyRing {
	ring, err := secrets.ParseKeyRing(activeID, active, previous)
	bs.Require().NoError(err)
	return ring
}

// RandomKEK returns the base64 of 32 random bytes.
func RandomKEK(t *testing.T) string {
	t.Helper()
	key := make([]byte, secrets.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(key)
}

// NewBox returns a Box over ring and the service's tenant_keys table.
func (bs *SettingsBaseTestSuite) NewBox(ctx context.Context, svc *frame.Service, ring *secrets.KeyRing) *secrets.Box {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	return secrets.NewBox(ring, repository.NewTenantKeyRepository(ctx, dbPool, svc.WorkManager()))
}

// NewBusiness wires the settings business as the runtime does: real
// repositories, the envelope Box over ring and a Keto-backed checker.
func (bs *SettingsBaseTestSuite) NewBusiness(
	ctx context.Context,
	svc *frame.Service,
	ring *secrets.KeyRing,
) business.SettingsBusiness {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	workMan := svc.WorkManager()
	checker := authorizer.NewFunctionChecker(svc.SecurityManager().GetAuthorizer(ctx), authz.NamespaceSetting)
	return business.NewSettingsBusiness(
		repository.NewReferenceRepository(ctx, dbPool, workMan),
		repository.NewSettingValRepository(ctx, dbPool, workMan),
		repository.NewSettingAuditRepository(ctx, dbPool, workMan),
		bs.NewBox(ctx, svc, ring),
		checker,
	)
}

// SeedServiceAccountPermission grants one service_setting permission to a
// service account profile directly (the granted_* tuple tenancy writes from
// a service-account policy).
func (bs *SettingsBaseTestSuite) SeedServiceAccountPermission(
	ctx context.Context,
	svc *frame.Service,
	tenantID, partitionID, profileID, permission string,
) {
	auth := svc.SecurityManager().GetAuthorizer(ctx)
	err := auth.WriteTuple(ctx, security.RelationTuple{
		Object:   security.ObjectRef{Namespace: authz.NamespaceSetting, ID: tenantID + "/" + partitionID},
		Relation: authz.GrantedRelation(permission),
		Subject:  security.SubjectRef{Namespace: authz.NamespaceProfileUser, ID: profileID},
	})
	bs.Require().NoError(err, "failed to seed service account permission")
}

func (bs *SettingsBaseTestSuite) TearDownSuite() {
	bs.FrameBaseTestSuite.TearDownSuite()
}

// WithTestDependancies Creates subtests with each known DependancyOption.
func (bs *SettingsBaseTestSuite) WithTestDependancies(
	t *testing.T,
	testFn func(t *testing.T, dep *definition.DependencyOption),
) {
	options := []*definition.DependencyOption{
		definition.NewDependancyOption(
			"default",
			util.RandomAlphaNumericString(DefaultRandomStringLength),
			bs.Resources(),
		),
	}

	frametests.WithTestDependencies(t, options, testFn)
}
