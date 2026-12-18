// Copyright 2023-2026 Ant Investor Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package business_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
)

// internalCtx is a service-account caller from another tenant (the payment
// service), as the payment checkout calls profile in production.
func internalCtx(ctx context.Context) context.Context {
	claims := &security.AuthenticationClaims{
		TenantID:    util.IDString(),
		PartitionID: util.IDString(),
		Roles:       []string{security.ConstantSystemInternalRole},
		Ext:         map[string]any{"service_account_id": util.IDString()},
	}
	claims.Subject = "service-payment-" + util.IDString()
	return claims.ClaimsToContext(ctx)
}

func observation(t *testing.T, name, contactID string) data.JSONMap {
	t.Helper()
	raw, err := json.Marshal(business.PaymentNameObservation{
		Name: name, Provider: "mpesa", ContactID: contactID,
		ObservedAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339),
	})
	require.NoError(t, err)
	return data.JSONMap{business.PropertyPaymentNameObservation: string(raw)}
}

type identityFixture struct {
	userCtx context.Context
	svcCtx  context.Context
	// creatorCtx is a platform service in the user's tenancy: it links the
	// contact of the profiles it creates at once.
	creatorCtx context.Context
	pb         business.ProfileBusiness
	repo       repository.PaymentIdentityRepository
}

func (pts *ProfileTestSuite) identityFixture(ctx context.Context, svc *frame.Service) identityFixture {
	tenantID, partitionID := util.IDString(), util.IDString()
	userCtx := pts.WithAuthClaims(ctx, tenantID, partitionID, util.IDString())
	pb, _ := pts.getProfileBusiness(userCtx, svc)
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	return identityFixture{
		creatorCtx: pts.WithServiceClaims(ctx, tenantID, partitionID),
		userCtx:    userCtx,
		svcCtx:     internalCtx(ctx),
		pb:         pb,
		repo:       repository.NewPaymentIdentityRepository(dbPool),
	}
}

func (f identityFixture) createProfile(t *testing.T, name string) *profilev1.ProfileObject {
	t.Helper()
	props, err := structpb.NewStruct(map[string]any{"au_name": name})
	require.NoError(t, err)
	p, err := f.pb.CreateProfile(f.creatorCtx, &profilev1.CreateRequest{
		Type:       profilev1.ProfileType_PERSON,
		Contact:    fmt.Sprintf("payer.%s@testing.com", util.RandomAlphaNumericString(10)),
		Properties: props,
	})
	require.NoError(t, err)
	return p
}

func (f identityFixture) observe(t *testing.T, profileID, name, contactID string) {
	t.Helper()
	_, err := f.pb.UpdateProfileProperties(f.svcCtx, profileID, observation(t, name, contactID), false)
	require.NoError(t, err)
}

func (f identityFixture) review(t *testing.T, profileID string) *models.PaymentIdentityReview {
	t.Helper()
	r, err := f.repo.Review(f.svcCtx, profileID)
	require.NoError(t, err)
	return r
}

func (pts *ProfileTestSuite) Test_PreferenceProperties_ValidatedAndCanonicalised() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "Amina Yusuf")

		tests := []struct {
			name    string
			props   data.JSONMap
			wantErr connect.Code
			want    map[string]string
		}{
			{"currency upper-cased", data.JSONMap{"preferred_currency": " kes "}, 0,
				map[string]string{"preferred_currency": "KES"}},
			{"language canonicalised", data.JSONMap{"preferred_language": "SW"}, 0,
				map[string]string{"preferred_language": "sw"}},
			{"language with region", data.JSONMap{"preferred_language": "en-us"}, 0,
				map[string]string{"preferred_language": "en-US"}},
			{"both cleared", data.JSONMap{"preferred_currency": "", "preferred_language": ""}, 0,
				map[string]string{"preferred_currency": "", "preferred_language": ""}},
			{"unknown currency", data.JSONMap{"preferred_currency": "XYZ"}, connect.CodeInvalidArgument, nil},
			{"malformed currency", data.JSONMap{"preferred_currency": "KESH"}, connect.CodeInvalidArgument, nil},
			{"non-string currency", data.JSONMap{"preferred_currency": 404}, connect.CodeInvalidArgument, nil},
			{"malformed language", data.JSONMap{"preferred_language": "not a tag!"}, connect.CodeInvalidArgument, nil},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				got, err := f.pb.UpdateProfileProperties(f.userCtx, p.GetId(), tc.props, false)
				if tc.wantErr != 0 {
					require.Error(t, err)
					require.Equal(t, tc.wantErr, connect.CodeOf(err))
					return
				}
				require.NoError(t, err)
				for k, v := range tc.want {
					require.Equal(t, v, got.GetProperties().AsMap()[k], k)
				}
			})
		}
	})
}

func (pts *ProfileTestSuite) Test_PaymentNameProperties_ReservedForInternalServices() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		tests := []struct {
			name    string
			ctx     context.Context
			props   data.JSONMap
			scoped  bool
			wantErr connect.Code
		}{
			{"owner cannot record a payer name", f.userCtx,
				observation(t, "Someone Else", ""), false, connect.CodePermissionDenied},
			{"owner cannot clear a review", f.userCtx,
				data.JSONMap{business.PropertyPaymentIdentityReview: "cleared"}, false, connect.CodePermissionDenied},
			{"computed summary cannot be written", f.svcCtx,
				data.JSONMap{business.PropertyPaymentIdentity: "{}"}, false, connect.CodeInvalidArgument},
			{"scoped observation refused", f.svcCtx,
				observation(t, "John Kamau", ""), true, connect.CodeInvalidArgument},
			{"blank name refused", f.svcCtx,
				observation(t, "  ", ""), false, connect.CodeInvalidArgument},
			{"not JSON refused", f.svcCtx,
				data.JSONMap{business.PropertyPaymentNameObservation: "John"}, false, connect.CodeInvalidArgument},
			{"clearing a profile with no review is not found", f.svcCtx,
				data.JSONMap{business.PropertyPaymentIdentityReview: "cleared"}, false, connect.CodeNotFound},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := f.pb.UpdateProfileProperties(tc.ctx, p.GetId(), tc.props, tc.scoped)
				require.Error(t, err)
				require.Equal(t, tc.wantErr, connect.CodeOf(err))
			})
		}
		require.Nil(t, f.review(t, p.GetId()), "no refused write may leave a review")
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_MatchingNameIsOKAndNeverAProperty() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		// An ordinary property in the same patch is still written.
		props := observation(t, "KAMAU JOHN M", "")
		props["org"] = "Acme"
		got, err := f.pb.UpdateProfileProperties(f.svcCtx, p.GetId(), props, false)
		require.NoError(t, err)
		require.Equal(t, "Acme", got.GetProperties().AsMap()["org"])

		review := f.review(t, p.GetId())
		require.NotNil(t, review)
		require.Equal(t, models.PaymentIdentityStatusOK, review.Status)
		require.Empty(t, review.Reasons)

		// The payer name is in no profile property, owner's view or otherwise.
		owner, err := f.pb.GetByID(f.userCtx, p.GetId())
		require.NoError(t, err)
		for _, key := range []string{
			business.PropertyPaymentNameObservation, business.PropertyPaymentIdentity,
			business.PropertyPaymentIdentityReview,
		} {
			_, present := owner.GetProperties().AsMap()[key]
			require.False(t, present, key)
		}
		history, err := f.pb.GetPropertyHistory(f.svcCtx, p.GetId(), business.PropertyPaymentNameObservation, "")
		require.NoError(t, err)
		require.Empty(t, history, "observations never reach the property ledger")
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_MismatchFlagsForReviewAndClearing() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		f.observe(t, p.GetId(), "Grace Achieng", "")
		review := f.review(t, p.GetId())
		require.Equal(t, models.PaymentIdentityStatusReview, review.Status)
		require.Equal(t, business.ReviewReasonProfileNameMismatch, review.Reasons)

		listed, err := f.pb.ListPaymentIdentityReviews(f.svcCtx, "", "review", 0, 0)
		require.NoError(t, err)
		summary := findSummary(t, listed, p.GetId())
		require.Equal(t, "review", summary.Status)
		require.Equal(t, "John Kamau", summary.ProfileName)
		require.Len(t, summary.Names, 1)
		require.Equal(t, "Grace Achieng", summary.Names[0].Name)
		require.False(t, summary.Names[0].MatchesProfile)

		// An admin clears it; the same mismatch again keeps it cleared.
		_, err = f.pb.UpdateProfileProperties(f.svcCtx, p.GetId(),
			data.JSONMap{business.PropertyPaymentIdentityReview: "cleared"}, false)
		require.NoError(t, err)
		require.Equal(t, models.PaymentIdentityStatusCleared, f.review(t, p.GetId()).Status)
		f.observe(t, p.GetId(), "Grace Achieng", "")
		require.Equal(t, models.PaymentIdentityStatusCleared, f.review(t, p.GetId()).Status)

		listed, err = f.pb.ListPaymentIdentityReviews(f.svcCtx, "", "review", 0, 0)
		require.NoError(t, err)
		require.Nil(t, findProfile(listed, p.GetId()), "cleared reviews leave the review list")

		// Two more different people: a new reason re-opens the review.
		f.observe(t, p.GetId(), "Peter Otieno", "")
		f.observe(t, p.GetId(), "Wanjiru Njeri", "")
		review = f.review(t, p.GetId())
		require.Equal(t, models.PaymentIdentityStatusReview, review.Status)
		require.Contains(t, review.Reasons, business.ReviewReasonManyPayerNames)
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_ProfileNameChangeIsReevaluated() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "J. Doe")

		f.observe(t, p.GetId(), "Grace Achieng", "")
		require.Equal(t, models.PaymentIdentityStatusReview, f.review(t, p.GetId()).Status)

		// The owner corrects their name to the one they pay under.
		_, err := f.pb.UpdateProfileProperties(f.userCtx, p.GetId(), data.JSONMap{"au_name": "Grace Achieng"}, false)
		require.NoError(t, err)
		review := f.review(t, p.GetId())
		require.Equal(t, models.PaymentIdentityStatusOK, review.Status)
		require.Empty(t, review.Reasons)

		// And a change away from it flags again.
		_, err = f.pb.UpdateProfileProperties(f.userCtx, p.GetId(), data.JSONMap{"au_name": "Mark Twain"}, false)
		require.NoError(t, err)
		require.Equal(t, business.ReviewReasonProfileNameMismatch, f.review(t, p.GetId()).Reasons)
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_RetainsOnlyRecentDistinctNames() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		f.observe(t, p.GetId(), "John Kamau", "")
		f.observe(t, p.GetId(), "JOHN KAMAU", "") // same name, counted
		for i := range 6 {
			f.observe(t, p.GetId(), fmt.Sprintf("Person Number%c", 'a'+i), "")
		}
		signals, err := f.repo.Signals(f.svcCtx, p.GetId())
		require.NoError(t, err)
		require.Len(t, signals, 5, "only the most recent distinct names are kept")
		for _, s := range signals {
			require.NotEqual(t, business.NameKey("John Kamau"), s.NameKey, "oldest name pruned")
		}
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_RepeatNameIsCounted() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		f.observe(t, p.GetId(), "John Kamau", "")
		f.observe(t, p.GetId(), "kamau  john", "")
		signals, err := f.repo.Signals(f.svcCtx, p.GetId())
		require.NoError(t, err)
		require.Len(t, signals, 1)
		require.Equal(t, 2, signals[0].Count)
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_SharedPayerContactFlagsEveryProfile() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		contactID := util.IDString()

		names := []string{"Alpha Mwangi", "Beta Mwangi", "Gamma Mwangi"}
		var ids []string
		for i, n := range names {
			p := f.createProfile(t, n)
			ids = append(ids, p.GetId())
			// Each pays under their own name from the same phone.
			f.observe(t, p.GetId(), n, contactID)
			if i < len(names)-1 {
				require.NotContains(t, f.review(t, p.GetId()).Reasons, business.ReviewReasonSharedPayerContact)
			}
		}
		for _, id := range ids {
			review := f.review(t, id)
			require.Equal(t, models.PaymentIdentityStatusReview, review.Status, id)
			require.Contains(t, review.Reasons, business.ReviewReasonSharedPayerContact, id)
			require.Equal(t, len(names), review.SharedContactProfiles, id)
		}
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_SharedFullNameFlagsButFirstNameAloneDoesNot() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)

		var full, first []string
		for range 5 {
			p := f.createProfile(t, "Different Person")
			full = append(full, p.GetId())
			f.observe(t, p.GetId(), "Zawadi Chepkoech", "")
			q := f.createProfile(t, "John Somebody")
			first = append(first, q.GetId())
			f.observe(t, q.GetId(), "JOHN", "")
		}
		for _, id := range full {
			require.Contains(t, f.review(t, id).Reasons, business.ReviewReasonSharedPayerName)
		}
		for _, id := range first {
			require.Equal(t, models.PaymentIdentityStatusOK, f.review(t, id).Status)
		}
	})
}

func (pts *ProfileTestSuite) Test_ListPaymentIdentityReviews_RejectsUnknownFilter() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		_, err := f.pb.ListPaymentIdentityReviews(f.svcCtx, "", "everything", 10, 0)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

func (pts *ProfileTestSuite) Test_ProfileContacts_CarryVerifiedFlag() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "Verified Person")
		require.Len(t, p.GetContacts(), 1)
		require.False(t, p.GetContacts()[0].GetVerified())

		contactRepo := repository.NewContactRepository(ctx,
			svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName), svc.WorkManager())
		contact, err := contactRepo.GetByID(f.svcCtx, p.GetContacts()[0].GetId())
		require.NoError(t, err)
		contact.VerificationID = util.IDString()
		_, err = contactRepo.Update(f.svcCtx, contact, "verification_id")
		require.NoError(t, err)

		got, err := f.pb.GetByID(f.userCtx, p.GetId())
		require.NoError(t, err)
		require.True(t, got.GetContacts()[0].GetVerified())

		found, _, err := f.pb.GetContacts(f.svcCtx, []string{contact.GetID()})
		require.NoError(t, err)
		require.Len(t, found, 1)
		require.True(t, found[0].GetVerified())
	})
}

func findProfile(list []*profilev1.ProfileObject, id string) *profilev1.ProfileObject {
	for _, p := range list {
		if p.GetId() == id {
			return p
		}
	}
	return nil
}

func findSummary(t *testing.T, list []*profilev1.ProfileObject, id string) business.PaymentIdentitySummary {
	t.Helper()
	p := findProfile(list, id)
	require.NotNil(t, p, "profile %s listed", id)
	raw, ok := p.GetProperties().AsMap()[business.PropertyPaymentIdentity].(string)
	require.True(t, ok, "payment_identity summary present")
	var s business.PaymentIdentitySummary
	require.NoError(t, json.Unmarshal([]byte(raw), &s))
	return s
}

func (pts *ProfileTestSuite) Test_CreateProfile_RejectsReservedPaymentNameKeys() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		for _, key := range []string{
			business.PropertyPaymentNameObservation, business.PropertyPaymentIdentity,
			business.PropertyPaymentIdentityReview,
		} {
			t.Run(key, func(t *testing.T) {
				props, err := structpb.NewStruct(map[string]any{key: `{"status":"ok"}`})
				require.NoError(t, err)
				for _, c := range []context.Context{f.userCtx, f.svcCtx} {
					_, err = f.pb.CreateProfile(c, &profilev1.CreateRequest{
						Type:       profilev1.ProfileType_PERSON,
						Contact:    fmt.Sprintf("reserved.%s@testing.com", util.RandomAlphaNumericString(10)),
						Properties: props,
					})
					require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				}
			})
		}
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_InvalidPropertyInSamePatchRecordsNothing() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		props := observation(t, "Grace Achieng", "")
		props["preferred_currency"] = "NOTACODE"
		_, err := f.pb.UpdateProfileProperties(f.svcCtx, p.GetId(), props, false)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		signals, err := f.repo.Signals(f.svcCtx, p.GetId())
		require.NoError(t, err)
		require.Empty(t, signals)
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_MergeMovesNamesToSurvivor() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		survivor := f.createProfile(t, "John Kamau")
		merged := f.createProfile(t, "John Kamau")

		f.observe(t, survivor.GetId(), "John Kamau", "")
		f.observe(t, merged.GetId(), "JOHN KAMAU", "")
		f.observe(t, merged.GetId(), "Grace Achieng", "")

		_, err := f.pb.MergeProfile(f.userCtx, &profilev1.MergeRequest{Id: survivor.GetId(), Mergeid: merged.GetId()})
		require.NoError(t, err)

		signals, err := f.repo.Signals(f.svcCtx, survivor.GetId())
		require.NoError(t, err)
		require.Len(t, signals, 2)
		counts := map[string]int{}
		for _, s := range signals {
			counts[s.NameKey] = s.Count
		}
		require.Equal(t, 2, counts[business.NameKey("John Kamau")], "shared name counted from both")
		require.Equal(t, business.ReviewReasonProfileNameMismatch, f.review(t, survivor.GetId()).Reasons)

		gone, err := f.repo.Signals(f.svcCtx, merged.GetId())
		require.NoError(t, err)
		require.Empty(t, gone, "merged profile keeps no names")
		require.Nil(t, f.review(t, merged.GetId()))
	})
}

func (pts *ProfileTestSuite) Test_PaymentName_ConcurrentObservationsOneReview() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")

		const n = 6
		errs := make(chan error, n)
		for i := range n {
			props := observation(t, fmt.Sprintf("Payer Number%c", 'a'+i), "")
			go func() {
				_, err := f.pb.UpdateProfileProperties(f.svcCtx, p.GetId(), props, false)
				errs <- err
			}()
		}
		for range n {
			require.NoError(t, <-errs)
		}
		review := f.review(t, p.GetId())
		require.NotNil(t, review)
		require.Equal(t, models.PaymentIdentityStatusReview, review.Status)
	})
}

func (pts *ProfileTestSuite) Test_ListPaymentIdentityReviews_TenantFilter() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		f := pts.identityFixture(ctx, svc)
		p := f.createProfile(t, "John Kamau")
		f.observe(t, p.GetId(), "Grace Achieng", "")

		stored, err := f.repo.Review(f.svcCtx, p.GetId())
		require.NoError(t, err)

		mine, err := f.pb.ListPaymentIdentityReviews(f.svcCtx, stored.TenantID, "review", 10, 0)
		require.NoError(t, err)
		require.NotNil(t, findProfile(mine, p.GetId()))

		other, err := f.pb.ListPaymentIdentityReviews(f.svcCtx, util.IDString(), "review", 10, 0)
		require.NoError(t, err)
		require.Nil(t, findProfile(other, p.GetId()))
	})
}
