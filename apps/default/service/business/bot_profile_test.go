package business_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/service/business"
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

		facts, err := tests.StagedFacts(ctx, svc, business.FactProfileCreated)
		require.NoError(t, err)
		count := 0
		for _, fact := range facts {
			if fact.AggregateID == id {
				count++
			}
		}
		require.Equal(t, 1, count, "exactly one profile.created fact is staged")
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
		{name: "placeholder id", id: "synchronise_partitions", clientID: "svc", botName: "svc"},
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

func newProfileRepo(ctx context.Context, svc *frame.Service) repository.ProfileRepository {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	return repository.NewProfileRepository(ctx, dbPool, svc.WorkManager())
}
