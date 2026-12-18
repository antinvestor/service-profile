package business_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/apps/default/tests"
)

func (pts *ProfileTestSuite) Test_EnsureBotProfile_CreatesMissingProfileOnce() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		ctx = pts.WithAuthClaims(ctx, util.IDString(), util.IDString(), util.IDString())
		pb, _ := pts.getProfileBusiness(ctx, svc)
		id := util.IDString()

		created, wasCreated, err := pb.EnsureBotProfile(ctx, id, "service-payment-dodo", "service-payment-dodo")
		require.NoError(t, err)
		require.True(t, wasCreated, "the first call creates the profile")
		require.Equal(t, id, created.GetId(), "the profile takes the id tenancy holds")
		require.Equal(t, profilev1.ProfileType_BOT, created.GetType())
		require.Equal(t, "service.payment.dodo", created.GetHandle())
		require.Equal(t, "service-payment-dodo", created.GetProperties().AsMap()["au_name"])
		require.Equal(t, "Service account bot (service-payment-dodo)",
			created.GetProperties().AsMap()["description"])

		again, wasCreated, err := pb.EnsureBotProfile(ctx, id, "service-payment-dodo", "renamed")
		require.NoError(t, err)
		require.False(t, wasCreated, "a second call finds the profile")
		require.Equal(t, id, again.GetId())
		require.Equal(t, created.GetHandle(), again.GetHandle(), "an existing profile is not changed")
		require.Equal(t, "service-payment-dodo", again.GetProperties().AsMap()["au_name"])

		stored, err := pb.GetByID(ctx, id)
		require.NoError(t, err)
		require.Equal(t, profilev1.ProfileType_BOT, stored.GetType())

		require.Equal(t, 1, stagedProfileCreatedFacts(ctx, t, svc, id),
			"exactly one profile.created fact is staged")
	})
}

// Some seeds bind service accounts to 26-character generated ids rather
// than xids (service-payment-dodo); those are ensured too.
func (pts *ProfileTestSuite) Test_EnsureBotProfile_AcceptsLongerGeneratedIDs() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)
		id := "01m9v31fv2" + strings.ToLower(util.RandomAlphaNumericString(16))

		created, wasCreated, err := pb.EnsureBotProfile(ctx, id, "service-payment-dodo", "service_payment_dodo")
		require.NoError(t, err)
		require.True(t, wasCreated)
		require.Equal(t, id, created.GetId())
		require.Equal(t, profilev1.ProfileType_BOT, created.GetType())
	})
}

// The synchronise-partitions service account keeps its pre-xid profile id
// (about 200 grants name it), so that exact id is ensured alongside
// generated ids; nothing else outside the generated-id format is.
func (pts *ProfileTestSuite) Test_EnsureBotProfile_AcceptsKnownLegacyIDs() {
	t := pts.T()

	testcases := []struct {
		name     string
		id       string
		clientID string
		botName  string
	}{
		{
			name: "legacy synchronise_partitions", id: "synchronise_partitions",
			clientID: "synchronise-partitions", botName: "synchronise_partitions",
		},
		{
			name: "xid", id: util.IDString(),
			clientID: "service-legacy-check", botName: "service-legacy-check",
		},
		{
			name: "longer generated id", id: "01m9v31fv2" + strings.ToLower(util.RandomAlphaNumericString(16)),
			clientID: "service-legacy-long", botName: "service-legacy-long",
		},
	}

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		for _, tt := range testcases {
			t.Run(tt.name, func(t *testing.T) {
				created, wasCreated, err := pb.EnsureBotProfile(ctx, tt.id, tt.clientID, tt.botName)
				require.NoError(t, err)
				require.True(t, wasCreated, "the first call creates the profile")
				require.Equal(t, tt.id, created.GetId(), "the profile keeps the id tenancy holds")
				require.Equal(t, profilev1.ProfileType_BOT, created.GetType())

				again, wasCreated, err := pb.EnsureBotProfile(ctx, tt.id, tt.clientID, tt.botName)
				require.NoError(t, err)
				require.False(t, wasCreated, "a second call finds the profile")
				require.Equal(t, tt.id, again.GetId())

				stored, err := pb.GetByID(ctx, tt.id)
				require.NoError(t, err)
				require.Equal(t, profilev1.ProfileType_BOT, stored.GetType())
				require.Equal(t, 1, stagedProfileCreatedFacts(ctx, t, svc, tt.id),
					"exactly one profile.created fact is staged")
			})
		}
	})
}

func (pts *ProfileTestSuite) Test_EnsureBotProfile_RefusesIDOfNonBotProfile() {
	t := pts.T()

	testcases := []struct {
		name        string
		profileType profilev1.ProfileType
		contact     string
	}{
		{name: "person", profileType: profilev1.ProfileType_PERSON, contact: "ensure.person@testing.com"},
		{name: "institution", profileType: profilev1.ProfileType_INSTITUTION, contact: "ensure.org@testing.com"},
	}

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		for _, tt := range testcases {
			t.Run(tt.name, func(t *testing.T) {
				existing, err := pb.CreateProfile(ctx, &profilev1.CreateRequest{
					Type: tt.profileType, Contact: tt.contact,
				})
				require.NoError(t, err)

				_, wasCreated, err := pb.EnsureBotProfile(ctx, existing.GetId(), "squatter", "squatter")
				require.Error(t, err)
				require.False(t, wasCreated)
				require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

				stored, err := pb.GetByID(ctx, existing.GetId())
				require.NoError(t, err)
				require.Equal(t, tt.profileType, stored.GetType(), "the profile keeps its type")
				require.Equal(t, existing.GetHandle(), stored.GetHandle())
			})
		}
	})
}

func (pts *ProfileTestSuite) Test_EnsureBotProfile_RejectsInvalidInput() {
	t := pts.T()

	testcases := []struct {
		name     string
		id       string
		clientID string
		botName  string
	}{
		{name: "empty id", id: "", clientID: "svc", botName: "svc"},
		{name: "underscore id", id: "other_bot", clientID: "svc", botName: "svc"},
		{name: "legacy id with suffix", id: "synchronise_partitions2", clientID: "svc", botName: "svc"},
		{name: "legacy id prefix", id: "synchronise_partition", clientID: "svc", botName: "svc"},
		{name: "legacy id upper case", id: "Synchronise_partitions", clientID: "svc", botName: "svc"},
		{name: "legacy id hyphenated", id: "synchronise-partitions", clientID: "svc", botName: "svc"},
		{name: "legacy id missing client id", id: "synchronise_partitions", clientID: "", botName: "svc"},
		{name: "id too short", id: "d75qclkpf2t1uum8ij4", clientID: "svc", botName: "svc"},
		{name: "id too long", id: "01m9v31fv2a86z6dhm111tgn1d01m9v31fv2a86z6d", clientID: "svc", botName: "svc"},
		{name: "upper case id", id: "D75QCLKPF2T1UUM8IJ4G", clientID: "svc", botName: "svc"},
		{name: "missing client id", id: util.IDString(), clientID: " ", botName: "svc"},
		{name: "missing name", id: util.IDString(), clientID: "svc", botName: ""},
	}

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		for _, tt := range testcases {
			t.Run(tt.name, func(t *testing.T) {
				_, wasCreated, err := pb.EnsureBotProfile(ctx, tt.id, tt.clientID, tt.botName)
				require.Error(t, err)
				require.False(t, wasCreated)
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			})
		}
	})
}

func (pts *ProfileTestSuite) Test_EnsureBotProfile_ConcurrentCallsCreateOneProfile() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)
		id := util.IDString()

		const callers = 8
		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			created int
			errs    []error
			ids     []string
		)
		for range callers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				profile, wasCreated, err := pb.EnsureBotProfile(ctx, id, "concurrent", "concurrent")
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, err)
					return
				}
				if wasCreated {
					created++
				}
				ids = append(ids, profile.GetId())
			}()
		}
		wg.Wait()

		require.Empty(t, errs, "every caller gets the bot profile")
		require.Equal(t, 1, created, "exactly one caller creates it")
		for _, got := range ids {
			require.Equal(t, id, got)
		}
		require.Equal(t, 1, stagedProfileCreatedFacts(ctx, t, svc, id),
			"exactly one profile.created fact is staged for the id")
	})
}

func (pts *ProfileTestSuite) Test_EnsureBotProfile_DeletedProfileKeepsItsID() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)
		id := util.IDString()

		_, wasCreated, err := pb.EnsureBotProfile(ctx, id, "retired", "retired")
		require.NoError(t, err)
		require.True(t, wasCreated)

		profileRepo := newProfileRepo(ctx, svc)
		require.NoError(t, profileRepo.Delete(ctx, id))

		_, wasCreated, err = pb.EnsureBotProfile(ctx, id, "retired", "retired")
		require.Error(t, err, "a deleted profile's id is not reused")
		require.False(t, wasCreated)
		require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	})
}

func (pts *ProfileTestSuite) Test_EnsureBotProfile_HonoursCancellation() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)
		id := util.IDString()

		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, wasCreated, err := pb.EnsureBotProfile(cancelled, id, "cancelled", "cancelled")
		require.Error(t, err)
		require.False(t, wasCreated)

		_, err = pb.GetByID(ctx, id)
		require.Error(t, err, "a cancelled call creates nothing")
	})
}

// seededBotProfileID is a bot profile created by the SQL migration
// 20261214_service_account_bot_profiles.sql (finance).
const seededBotProfileID = "db5itnspf2tft2pp30fg"

// An ensured bot is stored, and seen by every reader, the way a seeded bot
// is: no tenant, partition or access whoever asked for it, so lookups by id
// find it and tenant-scoped queries never list it.
func (pts *ProfileTestSuite) Test_EnsureBotProfile_StoresNoTenancyLikeSeededBots() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		callerID := util.IDString()
		ctx = pts.WithAuthClaims(ctx, util.IDString(), util.IDString(), callerID)
		pb, _ := pts.getProfileBusiness(ctx, svc)
		id := util.IDString()

		_, wasCreated, err := pb.EnsureBotProfile(ctx, id, "service-tenancy-ensured", "service-tenancy-ensured")
		require.NoError(t, err)
		require.True(t, wasCreated)

		type tenancyRow struct {
			ID          string
			TenantID    sql.NullString
			PartitionID sql.NullString
			AccessID    sql.NullString
			CreatedBy   sql.NullString
		}
		dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		var rows []tenancyRow
		require.NoError(t, dbPool.DB(tenancy.WithSkipEnforcement(ctx), true).
			Raw("SELECT id, tenant_id, partition_id, access_id, created_by FROM profiles WHERE id IN ?",
				[]string{id, seededBotProfileID}).
			Scan(&rows).Error)
		require.Len(t, rows, 2, "the ensured bot and the seeded bot are stored")

		for _, row := range rows {
			require.False(t, row.TenantID.Valid, "%s has no tenant", row.ID)
			require.False(t, row.PartitionID.Valid, "%s has no partition", row.ID)
			require.False(t, row.AccessID.Valid, "%s has no access", row.ID)
			if row.ID == id {
				require.Equal(t, callerID, row.CreatedBy.String, "the row records who ensured it")
			}
		}

		for _, botID := range []string{id, seededBotProfileID} {
			stored, getErr := pb.GetByID(ctx, botID)
			require.NoError(t, getErr, "a lookup by id finds %s", botID)
			require.Equal(t, profilev1.ProfileType_BOT, stored.GetType())

			var visible int64
			require.NoError(t, dbPool.DB(ctx, true).Model(&models.Profile{}).
				Where("id = ?", botID).Count(&visible).Error)
			require.Zero(t, visible, "a query scoped to the caller's tenancy does not list %s", botID)
		}
	})
}

// failingReread wraps the profile repository: the first GetByID reports no
// row, so EnsureBotProfile tries to create a profile that already exists,
// and the re-read after the conflict fails with rereadErr.
type failingReread struct {
	repository.ProfileRepository

	reads     atomic.Int32
	rereadErr error
}

func (r *failingReread) GetByID(_ context.Context, _ string) (*models.Profile, error) {
	if r.reads.Add(1) == 1 {
		return nil, gorm.ErrRecordNotFound
	}
	return nil, r.rereadErr
}

// After a primary-key conflict only a missing row means the id is
// unavailable; any other re-read failure keeps its own, retryable, code.
func (pts *ProfileTestSuite) Test_EnsureBotProfile_ConflictRereadFailureKeepsItsCode() {
	t := pts.T()

	testcases := []struct {
		name      string
		rereadErr error
		wantCode  connect.Code
	}{
		{name: "profile deleted", rereadErr: gorm.ErrRecordNotFound, wantCode: connect.CodeAlreadyExists},
		{
			name:      "connection lost",
			rereadErr: errors.New("read tcp 10.0.0.1:5432: connection reset by peer"),
			wantCode:  connect.CodeUnavailable,
		},
		{name: "context cancelled", rereadErr: context.Canceled, wantCode: connect.CodeInternal},
	}

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		accountBiz := tests.NewAccountBusiness(ctx, svc, tests.NewTestDeriver(t), 0, tests.AsService)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		for _, tt := range testcases {
			t.Run(tt.name, func(t *testing.T) {
				id := util.IDString()
				_, wasCreated, err := pb.EnsureBotProfile(ctx, id, "reread", "reread")
				require.NoError(t, err)
				require.True(t, wasCreated)

				repo := &failingReread{rereadErr: tt.rereadErr}
				flaky, _ := pts.getProfileBusinessOver(ctx, svc, accountBiz,
					func(inner repository.ProfileRepository) repository.ProfileRepository {
						repo.ProfileRepository = inner
						return repo
					})

				_, wasCreated, err = flaky.EnsureBotProfile(ctx, id, "reread", "reread")
				require.Error(t, err)
				require.False(t, wasCreated)
				require.Equal(t, int32(2), repo.reads.Load(), "the profile is re-read after the conflict")
				require.Equal(t, tt.wantCode, connect.CodeOf(err))
				require.ErrorIs(t, err, tt.rereadErr, "the re-read failure is the cause")
			})
		}
	})
}

func stagedProfileCreatedFacts(ctx context.Context, t *testing.T, svc *frame.Service, id string) int {
	t.Helper()
	facts, err := tests.StagedFacts(ctx, svc, business.FactProfileCreated)
	require.NoError(t, err)
	count := 0
	for _, fact := range facts {
		if fact.AggregateID == id {
			count++
		}
	}
	return count
}

func newProfileRepo(ctx context.Context, svc *frame.Service) repository.ProfileRepository {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	return repository.NewProfileRepository(ctx, dbPool, svc.WorkManager())
}
