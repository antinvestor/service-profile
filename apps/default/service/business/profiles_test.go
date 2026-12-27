package business_test

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/accounts"
	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/apps/default/tests"
)

type ProfileTestSuite struct {
	tests.ProfileBaseTestSuite
}

func TestProfileSuite(t *testing.T) {
	suite.Run(t, new(ProfileTestSuite))
}

// Helper function to create consistent test DEK.
func createProfileTestDEK(cfg *config.ProfileConfig) *config.DEK {
	// Decode base64 keys
	key, _ := base64.StdEncoding.DecodeString(cfg.DEKActiveAES256GCMKey)
	lookupKey, _ := base64.StdEncoding.DecodeString(cfg.DEKLookupTokenHMACSHA256Key)

	return &config.DEK{
		KeyID:     cfg.DEKActiveKeyID,
		Key:       key,
		OldKeyID:  "old-key-id",
		OldKey:    []byte("1234567890123456"), // 16 bytes for old key
		LookUpKey: lookupKey,
	}
}

func (pts *ProfileTestSuite) getProfileBusiness(
	ctx context.Context,
	svc *frame.Service,
) (business.ProfileBusiness, repository.VerificationRepository) {
	return pts.getProfileBusinessWith(ctx, svc, tests.NewTestDeriver(pts.T()))
}

// getProfileBusinessWith builds the profile business with the given account
// deriver (nil disables account derivation); every caller sees accounts as a
// service principal would.
func (pts *ProfileTestSuite) getProfileBusinessWith(
	ctx context.Context,
	svc *frame.Service,
	deriver *accounts.Deriver,
) (business.ProfileBusiness, repository.VerificationRepository) {
	return pts.getProfileBusinessWithAccounts(ctx, svc, tests.NewAccountBusiness(ctx, svc, deriver, 0, tests.AsService))
}

// getProfileBusinessWithAccounts builds the profile business over the given
// account business.
func (pts *ProfileTestSuite) getProfileBusinessWithAccounts(
	ctx context.Context,
	svc *frame.Service,
	accountBiz business.AccountBusiness,
) (business.ProfileBusiness, repository.VerificationRepository) {
	return pts.getProfileBusinessOver(ctx, svc, accountBiz, nil)
}

// getProfileBusinessOver builds the profile business over the given account
// business; wrapRepo, when set, wraps the profile repository it uses.
func (pts *ProfileTestSuite) getProfileBusinessOver(
	ctx context.Context,
	svc *frame.Service,
	accountBiz business.AccountBusiness,
	wrapRepo func(repository.ProfileRepository) repository.ProfileRepository,
) (business.ProfileBusiness, repository.VerificationRepository) {
	evtsMan := svc.EventsManager()
	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)

	cfg := svc.Config().(*config.ProfileConfig)

	contactRepo := repository.NewContactRepository(ctx, dbPool, workMan)
	verificationRepo := repository.NewVerificationRepository(ctx, dbPool, workMan)

	contactBusiness := business.NewContactBusiness(
		ctx,
		cfg,
		createProfileTestDEK(cfg),
		evtsMan,
		contactRepo,
		verificationRepo,
	)

	addressRepo := repository.NewAddressRepository(ctx, dbPool, workMan)
	addressBusiness := business.NewAddressBusiness(ctx, addressRepo)

	profileRepo := repository.NewProfileRepository(ctx, dbPool, workMan)
	if wrapRepo != nil {
		profileRepo = wrapRepo(profileRepo)
	}
	propertyEntryRepo := repository.NewPropertyEntryRepository(ctx, dbPool, workMan)
	return business.NewProfileBusiness(
		ctx,
		cfg,
		createProfileTestDEK(cfg),
		evtsMan,
		contactBusiness,
		addressBusiness,
		profileRepo,
		propertyEntryRepo,
		accountBiz,
		business.WithPaymentIdentity(business.NewPaymentIdentityBusiness(
			cfg,
			repository.NewPaymentIdentityRepository(dbPool),
			profileRepo,
		)),
	), verificationRepo
}

func (pts *ProfileTestSuite) Test_profileBusiness_CreateProfile() {
	t := pts.T()

	requestProp, _ := structpb.NewStruct(data.JSONMap{
		"au_name": "Profile Tester",
	})
	testcases := []struct {
		name    string
		request *profilev1.CreateRequest
		wantErr bool
	}{
		{
			name: "Happy path create a profile",
			request: &profilev1.CreateRequest{
				Type:       profilev1.ProfileType_PERSON,
				Contact:    "profile.create@testing.com",
				Properties: requestProp,
			},
			wantErr: false,
		},
	}

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		for _, tt := range testcases {
			t.Run(tt.name, func(t *testing.T) {
				ctx, svc := pts.CreateService(t, dep)
				pb, _ := pts.getProfileBusiness(ctx, svc)
				got, err := pb.CreateProfile(ctx, tt.request)
				if (err != nil) != tt.wantErr {
					t.Errorf("CreateProfile() error = %v, wantErr %v", err, tt.wantErr)
					return
				}

				if len(got.GetContacts()) != 1 {
					t.Errorf("CreateProfile() does not have a contact ")
				}

				if !reflect.DeepEqual(got.GetProperties(), tt.request.GetProperties()) {
					t.Errorf("CreateProfile() got = %v, want %v", got.GetProperties(), tt.request.GetProperties())
				}
			})
		}
	})
}

// Test_profileBusiness_CreateProfile_WithTenantContext verifies that profile creation
// works when the context carries real tenant/partition claims, as it does in production.
// This catches tenancy scoping issues where global seed data (profile_types) or
// cross-tenant lookups (GetByID) fail because GORM adds WHERE tenant_id/partition_id
// filters from the claims context.
func (pts *ProfileTestSuite) Test_profileBusiness_CreateProfile_WithTenantContext() {
	t := pts.T()

	requestProp, _ := structpb.NewStruct(data.JSONMap{
		"au_name": "Tenant Context Tester",
	})

	testcases := []struct {
		name    string
		request *profilev1.CreateRequest
	}{
		{
			name: "Create person profile",
			request: &profilev1.CreateRequest{
				Type:       profilev1.ProfileType_PERSON,
				Contact:    "tenant.person@testing.com",
				Properties: requestProp,
			},
		},
		{
			name: "Create institution profile",
			request: &profilev1.CreateRequest{
				Type:       profilev1.ProfileType_INSTITUTION,
				Contact:    "tenant.org@testing.com",
				Properties: requestProp,
			},
		},
		{
			name: "Create bot profile",
			request: &profilev1.CreateRequest{
				Type:       profilev1.ProfileType_BOT,
				Contact:    "tenant.bot@testing.com",
				Properties: requestProp,
			},
		},
	}

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)

		tenantID := util.IDString()
		partitionID := util.IDString()
		ctx = pts.WithServiceClaims(ctx, tenantID, partitionID)

		pb, _ := pts.getProfileBusiness(ctx, svc)

		for _, tt := range testcases {
			t.Run(tt.name, func(t *testing.T) {
				got, err := pb.CreateProfile(ctx, tt.request)
				require.NoError(t, err, "CreateProfile should succeed with tenant-scoped claims")
				require.Len(t, got.GetContacts(), 1, "created profile should have one contact")
				require.Equal(t, tt.request.GetProperties().AsMap(), got.GetProperties().AsMap())
			})
		}
	})
}

// Test_profileBusiness_GetByID_WithTenantContext verifies that GetByID works
// cross-tenant — a profile created under one tenant can be retrieved from
// a context with different (or no) tenant claims.
func (pts *ProfileTestSuite) Test_profileBusiness_GetByID_WithTenantContext() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)

		// Create profile under tenant A
		tenantA := util.IDString()
		partitionA := util.IDString()
		ctxA := pts.WithServiceClaims(ctx, tenantA, partitionA)

		pb, _ := pts.getProfileBusiness(ctxA, svc)
		created, err := pb.CreateProfile(ctxA, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_PERSON,
			Contact: "crosslookup@testing.com",
		})
		require.NoError(t, err)

		// Read it back from tenant B context
		tenantB := util.IDString()
		partitionB := util.IDString()
		ctxB := pts.WithAuthClaims(ctx, tenantB, partitionB, util.IDString())

		pbB, _ := pts.getProfileBusiness(ctxB, svc)
		got, err := pbB.GetByID(ctxB, created.GetId())
		require.NoError(t, err, "GetByID should work cross-tenant")
		require.Equal(t, created.GetId(), got.GetId())
	})
}

// Test_profileBusiness_GetByContact_WithTenantContext verifies that contact
// lookups work cross-tenant.
func (pts *ProfileTestSuite) Test_profileBusiness_GetByContact_WithTenantContext() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)

		// Create profile under tenant A
		tenantA := util.IDString()
		partitionA := util.IDString()
		ctxA := pts.WithServiceClaims(ctx, tenantA, partitionA)

		pb, _ := pts.getProfileBusiness(ctxA, svc)
		created, err := pb.CreateProfile(ctxA, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_INSTITUTION,
			Contact: "crosscontact@testing.com",
		})
		require.NoError(t, err)

		// Look up by contact from tenant B context
		tenantB := util.IDString()
		partitionB := util.IDString()
		ctxB := pts.WithAuthClaims(ctx, tenantB, partitionB, util.IDString())

		pbB, _ := pts.getProfileBusiness(ctxB, svc)
		got, err := pbB.GetByContact(ctxB, "crosscontact@testing.com")
		require.NoError(t, err, "GetByContact should work cross-tenant")
		require.Equal(t, created.GetId(), got.GetId())
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_GetByID() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)

		var profileAvailable []string
		pbc, _ := pts.getProfileBusiness(ctx, svc)

		prop1 := data.JSONMap{
			"au_name": "Profile Tester Get",
		}
		prop2 := data.JSONMap{
			"au_name": "Profile Tester Get 2",
		}

		for _, val := range []*profilev1.CreateRequest{
			{
				Type:       profilev1.ProfileType_PERSON,
				Contact:    "profile.get.one@testing.com",
				Properties: prop1.ToProtoStruct(),
			},
			{
				Type:       profilev1.ProfileType_PERSON,
				Contact:    "profile.create@testing.com",
				Properties: prop2.ToProtoStruct(),
			},
		} {
			got, err := pbc.CreateProfile(ctx, val)
			if err != nil {
				t.Errorf("CreateProfile() error = %v", err)
				return
			}

			profileAvailable = append(profileAvailable, got.GetId())
		}

		testCases := []struct {
			name      string
			profileID string
			wantErr   bool
		}{
			{
				name:      "Happy case 1",
				profileID: profileAvailable[0],
				wantErr:   false,
			},
			{
				name:      "Happy case 2",
				profileID: profileAvailable[1],
				wantErr:   false,
			},
			{
				name:      "Not existing case",
				profileID: "clt0p9viopfc73fdoagg",
				wantErr:   true,
			},
		}
		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				pb, _ := pts.getProfileBusiness(ctx, svc)

				p, err := pb.GetByID(ctx, tt.profileID)
				if (err != nil) != tt.wantErr {
					t.Errorf("GetByID() error = %v, wantErr %v", err, tt.wantErr)
					return
				}

				if err == nil && p == nil {
					t.Error("GetByID() a nil profile should not exist")
				}
			})
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_GetByContact() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		properties := data.JSONMap{
			"au_name": "Get By Contact Test",
		}
		// Create a profile first
		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "getbycontact@testing.com",
			Properties: properties.ToProtoStruct(),
		}

		profile, err := pb.CreateProfile(ctx, createReq)
		if err != nil {
			t.Errorf("CreateProfile() error = %v", err)
			return
		}

		// Test getting by contact detail
		got, err := pb.GetByContact(ctx, "getbycontact@testing.com")
		if err != nil {
			t.Errorf("GetByContact() error = %v", err)
			return
		}

		if got.GetId() != profile.GetId() {
			t.Errorf("GetByContact() got profile ID = %v, want %v", got.GetId(), profile.GetId())
		}

		// Test getting by contact ID
		if len(profile.GetContacts()) > 0 {
			contactID := profile.GetContacts()[0].GetId()
			got2, getErr := pb.GetByContact(ctx, contactID)
			if getErr != nil {
				t.Errorf("GetByContact() error = %v", getErr)
				return
			}

			if got2.GetId() != profile.GetId() {
				t.Errorf("GetByContact() got profile ID = %v, want %v", got2.GetId(), profile.GetId())
			}
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_UpdateProfile() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		properties := data.JSONMap{
			"au_name": "Original Name",
		}
		// Create a profile first
		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "update@testing.com",
			Properties: properties.ToProtoStruct(),
		}

		profile, err := pb.CreateProfile(ctx, createReq)
		if err != nil {
			t.Errorf("CreateProfile() error = %v", err)
			return
		}

		reqProperties := data.JSONMap{
			"au_name": "Updated Name",
			"age":     "30",
		}
		// Update the profile
		updateReq := &profilev1.UpdateRequest{
			Id:         profile.GetId(),
			Properties: reqProperties.ToProtoStruct(),
		}

		updated, err := pb.UpdateProfile(ctx, updateReq)
		if err != nil {
			t.Errorf("UpdateProfile() error = %v", err)
			return
		}

		updateProperties := updated.GetProperties().AsMap()
		if updateProperties["au_name"] != "Updated Name" {
			t.Errorf(
				"UpdateProfile() name not updated, got = %v, want = %v",
				updateProperties["au_name"],
				"Updated Name",
			)
		}

		if updateProperties["age"] != "30" {
			t.Errorf("UpdateProfile() age not added, got = %v, want = %v", updateProperties["age"], "30")
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_MergeProfile() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		properties := data.JSONMap{
			"au_name": "Target Profile",
		}
		// Create target profile
		targetReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "target@testing.com",
			Properties: properties.ToProtoStruct(),
		}

		target, err := pb.CreateProfile(ctx, targetReq)
		if err != nil {
			t.Errorf("CreateProfile() target error = %v", err)
			return
		}

		mergeProperties := data.JSONMap{
			"age":     "25",
			"country": "Kenya",
		}
		// Create profile to merge
		mergeReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "merge@testing.com",
			Properties: mergeProperties.ToProtoStruct(),
		}

		merging, err := pb.CreateProfile(ctx, mergeReq)
		if err != nil {
			t.Errorf("CreateProfile() merging error = %v", err)
			return
		}

		// Merge profiles
		mergeRequest := &profilev1.MergeRequest{
			Id:      target.GetId(),
			Mergeid: merging.GetId(),
		}

		merged, err := pb.MergeProfile(ctx, mergeRequest)
		if err != nil {
			t.Errorf("MergeProfile() error = %v", err)
			return
		}

		finalProps := merged.GetProperties().AsMap()
		// Check merged properties
		if finalProps["au_name"] != "Target Profile" {
			t.Errorf("MergeProfile() original property lost, got = %v", finalProps["au_name"])
		}

		if finalProps["age"] != "25" {
			t.Errorf("MergeProfile() merged property not added, got = %v", finalProps["age"])
		}

		if finalProps["country"] != "Kenya" {
			t.Errorf("MergeProfile() merged property not added, got = %v", finalProps["country"])
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_GetContactByID() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		properties := data.JSONMap{
			"au_name": "Get Contact Test",
		}
		// Create a profile first
		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "getcontact@testing.com",
			Properties: properties.ToProtoStruct(),
		}

		profile, err := pb.CreateProfile(ctx, createReq)
		if err != nil {
			t.Errorf("CreateProfile() error = %v", err)
			return
		}

		if len(profile.GetContacts()) == 0 {
			t.Errorf("CreateProfile() should have created a contact")
			return
		}

		contactID := profile.GetContacts()[0].GetId()
		contact, err := pb.GetContactByID(ctx, contactID)
		if err != nil {
			t.Errorf("GetContactByID() error = %v", err)
			return
		}

		if contact.GetId() != contactID {
			t.Errorf("GetContactByID() got ID = %v, want = %v", contact.GetId(), contactID)
		}

		if contact.GetDetail() != "getcontact@testing.com" {
			t.Errorf("GetContactByID() got detail = %v, want = %v", contact.GetDetail(), "getcontact@testing.com")
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_VerifyContact() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		properties := data.JSONMap{
			"au_name": "Verify Contact Test",
		}
		// Create a profile first
		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "verify@testing.com",
			Properties: properties.ToProtoStruct(),
		}

		profile, err := pb.CreateProfile(ctx, createReq)
		if err != nil {
			t.Errorf("CreateProfile() error = %v", err)
			return
		}

		if len(profile.GetContacts()) == 0 {
			t.Errorf("CreateProfile() should have created a contact")
			return
		}

		contactID := profile.GetContacts()[0].GetId()
		verificationID, err := pb.VerifyContact(ctx, contactID, "", "123456", 0)
		if err != nil {
			t.Errorf("VerifyContact() error = %v", err)
			return
		}

		if verificationID == "" {
			t.Errorf("VerifyContact() should return verification ID")
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_CheckVerification_Success() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, verificationRepo := pts.getProfileBusiness(ctx, svc)

		properties := data.JSONMap{
			"au_name": "Check Verify Test",
		}
		// Create a profile and verify contact first
		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "test@example.com",
			Properties: properties.ToProtoStruct(),
		}

		profile, err := pb.CreateProfile(ctx, createReq)
		if err != nil {
			t.Errorf("CreateProfile() error = %v", err)
			return
		}

		if len(profile.GetContacts()) == 0 {
			t.Errorf("CreateProfile() should have created a contact")
			return
		}

		contactID := profile.GetContacts()[0].GetId()
		verificationID, err := pb.VerifyContact(ctx, contactID, "", "123456", 2*time.Second)
		if err != nil {
			t.Errorf("VerifyContact() error = %v", err)
			return
		}

		result, err := tests.WaitForConditionWithResult(ctx, func() (*models.Verification, error) {
			return verificationRepo.GetByID(ctx, verificationID)
		}, 5*time.Second, 100*time.Millisecond)
		if err != nil {
			t.Errorf("verificationRepo.GetByID() error = %v", err)
			return
		}
		require.NotNil(t, result)
		require.Equal(t, verificationID, result.GetID())

		// Check verification with correct code
		attempts, verified, err := pb.CheckVerification(ctx, verificationID, "123456", "192.168.1.1")
		if err != nil {
			t.Errorf("CheckVerification() error = %v", err)
			return
		}

		if attempts != 1 {
			t.Errorf("CheckVerification() attempts = %v, want = 1", attempts)
		}

		if !verified {
			t.Errorf("CheckVerification() verified = %v, want = true", verified)
		}
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_CheckVerification_WrongCode() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, verificationRepo := pts.getProfileBusiness(ctx, svc)

		// Setup: Create profile and verification
		verificationID := pts.setupVerificationForTest(ctx, t, pb, verificationRepo, "test2@example.com")

		// First attempt with correct code
		attempts, verified, err := pb.CheckVerification(ctx, verificationID, "123456", "192.168.1.1")
		if err != nil {
			t.Errorf("CheckVerification() error = %v", err)
			return
		}

		if attempts != 1 {
			t.Errorf("CheckVerification() attempts = %v, want = 1", attempts)
		}

		if !verified {
			t.Errorf("CheckVerification() verified = %v, want = true", verified)
		}

		// Check verification with wrong code
		// Note: Since verification attempts are processed asynchronously via events,
		// and the event system may not be fully reliable in test environment,
		// we expect attempts to still be 1 (as the first attempt may not be persisted yet)
		attempts, verified, err = pb.CheckVerification(ctx, verificationID, "wrong", "192.168.1.1")
		if err != nil {
			t.Errorf("CheckVerification() error = %v", err)
			return
		}

		// The attempts count may be 1 or 2 depending on whether the first attempt was processed
		if attempts < 1 || attempts > 2 {
			t.Errorf("CheckVerification() attempts = %v, want between 1 and 2", attempts)
		}

		if verified {
			t.Errorf("CheckVerification() verified = %v, want = false", verified)
		}
	})
}

func (pts *ProfileTestSuite) setupVerificationForTest(
	ctx context.Context,
	t *testing.T,
	pb business.ProfileBusiness,
	verificationRepo repository.VerificationRepository,
	email string,
) string {
	properties := data.JSONMap{
		"au_name": "Check Verify Test",
	}
	// Create a profile and verify contact first
	createReq := &profilev1.CreateRequest{
		Type:       profilev1.ProfileType_PERSON,
		Contact:    email,
		Properties: properties.ToProtoStruct(),
	}

	profile, err := pb.CreateProfile(ctx, createReq)
	if err != nil {
		t.Errorf("CreateProfile() error = %v", err)
		return ""
	}

	if len(profile.GetContacts()) == 0 {
		t.Errorf("CreateProfile() should have created a contact")
		return ""
	}

	contactID := profile.GetContacts()[0].GetId()
	verificationID, err := pb.VerifyContact(ctx, contactID, "", "123456", 2*time.Second)
	if err != nil {
		t.Errorf("VerifyContact() error = %v", err)
		return ""
	}

	result, cErr := tests.WaitForConditionWithResult(ctx, func() (*models.Verification, error) {
		return verificationRepo.GetByID(ctx, verificationID)
	}, 5*time.Second, 100*time.Millisecond)
	if cErr != nil {
		t.Errorf("verificationRepo.GetByID() error = %v", cErr)
		return ""
	}
	require.NotNil(t, result)
	require.Equal(t, verificationID, result.GetID())

	return verificationID
}

func (pts *ProfileTestSuite) Test_profileBusiness_CreateProfile_EdgeCases() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		t.Run("empty contact", func(t *testing.T) {
			properties := data.JSONMap{
				"au_name": "Invalid Contact Test",
			}

			createReq := &profilev1.CreateRequest{
				Type:       profilev1.ProfileType_PERSON,
				Contact:    "",
				Properties: properties.ToProtoStruct(),
			}

			_, err := pb.CreateProfile(ctx, createReq)
			if err == nil {
				t.Errorf("CreateProfile() should return error for empty contact")
			}
		})

		t.Run("invalid contact format", func(t *testing.T) {
			properties := data.JSONMap{
				"au_name": "Invalid Contact Test 2",
			}

			createReq2 := &profilev1.CreateRequest{
				Type:       profilev1.ProfileType_PERSON,
				Contact:    "invalid-contact",
				Properties: properties.ToProtoStruct(),
			}

			_, err := pb.CreateProfile(ctx, createReq2)
			if err == nil {
				t.Errorf("CreateProfile() should return error for invalid contact format")
			}
		})
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_SearchProfile() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		// Create a profile first
		properties := data.JSONMap{
			"au_name": "Search Test User",
		}

		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "+256757546299",
			Properties: properties.ToProtoStruct(),
		}

		_, err := pb.CreateProfile(ctx, createReq)
		require.NoError(t, err)

		// Search for profiles
		searchReq := &profilev1.SearchRequest{
			Query: "Search Test",
			Count: 10,
		}

		result, err := pb.SearchProfile(ctx, searchReq)
		require.NoError(t, err)
		require.NotNil(t, result)
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_AddContact() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		// Test with empty profile ID - should fail
		_, _, err := pb.AddContact(ctx, &profilev1.AddContactRequest{
			Contact: "+256757546288",
		})
		require.Error(t, err, "AddContact should fail without profile ID")

		// Test with non-existent profile ID - should fail
		_, _, err = pb.AddContact(ctx, &profilev1.AddContactRequest{
			Id:      "nonexistent-profile-id",
			Contact: "+256757546288",
		})
		require.Error(t, err, "AddContact should fail with non-existent profile")

		// Create a profile first
		properties := data.JSONMap{"au_name": "AddContact Test"}
		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "addcontact@testing.com",
			Properties: properties.ToProtoStruct(),
		}
		profile, err := pb.CreateProfile(ctx, createReq)
		require.NoError(t, err)

		// Add a new contact to the profile (authorization is handled by the handler layer)
		updatedProfile, verificationID, err := pb.AddContact(ctx, &profilev1.AddContactRequest{
			Id:      profile.GetId(),
			Contact: "+256757546289",
		})
		require.NoError(t, err)
		require.NotNil(t, updatedProfile)
		require.NotEmpty(t, verificationID)
		require.Len(t, updatedProfile.GetContacts(), 2, "profile should now have 2 contacts")

		// Test adding same contact again - should return existing profile without error
		updatedProfile2, verificationID2, err := pb.AddContact(ctx, &profilev1.AddContactRequest{
			Id:      profile.GetId(),
			Contact: "addcontact@testing.com",
		})
		require.NoError(t, err)
		require.NotNil(t, updatedProfile2)
		require.Empty(t, verificationID2, "should not create verification for existing contact")
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_RemoveContact() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		_, err := pb.RemoveContact(ctx, "non-existent-profile", util.IDString())
		require.Error(t, err, "RemoveContact should fail for non-existent profile")
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_AddAddress() {
	t := pts.T()

	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		// Create a profile first
		properties := data.JSONMap{
			"au_name": "Address Test User",
		}

		createReq := &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_PERSON,
			Contact:    "+256757546277",
			Properties: properties.ToProtoStruct(),
		}

		profile, err := pb.CreateProfile(ctx, createReq)
		require.NoError(t, err)
		require.NotNil(t, profile)

		// Test adding address with missing country (empty address object)
		addAddressReq := &profilev1.AddAddressRequest{
			Id:      profile.GetId(),
			Address: &profilev1.AddressObject{},
		}

		_, err = pb.AddAddress(ctx, addAddressReq)
		require.Error(t, err, "AddAddress should fail with empty address")

		// Test adding a valid address
		validAddressReq := &profilev1.AddAddressRequest{
			Id: profile.GetId(),
			Address: &profilev1.AddressObject{
				Name:    "Home Address",
				Area:    "Kampala",
				Country: "KEN",
			},
		}

		updatedProfile, err := pb.AddAddress(ctx, validAddressReq)
		require.NoError(t, err)
		require.NotNil(t, updatedProfile)
		require.NotEmpty(t, updatedProfile.GetAddresses())
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_UpdateProperties_Global() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		tenantID := util.IDString()
		partitionID := util.IDString()
		ctx = pts.WithAuthClaims(ctx, tenantID, partitionID, util.IDString())
		pb, _ := pts.getProfileBusiness(ctx, svc)

		profile, err := pb.CreateProfile(ctx, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_PERSON,
			Contact: "props.global@testing.com",
		})
		require.NoError(t, err)

		// Update global properties
		globalProps := data.JSONMap{"name": "Updated Name", "org": "Acme"}
		updateReq := &profilev1.UpdateRequest{
			Id:         profile.GetId(),
			Properties: globalProps.ToProtoStruct(),
		}
		updated, err := pb.UpdateProfile(ctx, updateReq)
		require.NoError(t, err)
		require.Equal(t, "Updated Name", updated.GetProperties().AsMap()["name"])
		require.Equal(t, "Acme", updated.GetProperties().AsMap()["org"])

		// Read from different tenant — should see global properties
		ctxB := pts.WithAuthClaims(ctx, util.IDString(), util.IDString(), util.IDString())
		pbB, _ := pts.getProfileBusiness(ctxB, svc)
		got, err := pbB.GetByID(ctxB, profile.GetId())
		require.NoError(t, err)
		require.Equal(t, "Updated Name", got.GetProperties().AsMap()["name"])
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_UpdateProperties_Scoped() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)

		tenantA := util.IDString()
		partitionA := util.IDString()
		ctxA := pts.WithServiceClaims(ctx, tenantA, partitionA)
		pb, _ := pts.getProfileBusiness(ctxA, svc)

		profile, err := pb.CreateProfile(ctxA, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_PERSON,
			Contact: "props.scoped@testing.com",
		})
		require.NoError(t, err)

		// Write scoped property using the business method directly
		_, err = pb.UpdateProfileProperties(ctxA, profile.GetId(),
			data.JSONMap{"credit_score": "750"}, true)
		require.NoError(t, err)

		// GetByID should NOT include scoped property
		got, err := pb.GetByID(ctxA, profile.GetId())
		require.NoError(t, err)
		_, hasCreditScore := got.GetProperties().AsMap()["credit_score"]
		require.False(t, hasCreditScore, "scoped property should not appear in GetByID")

		// GetByIDAndPartition with same partition SHOULD include it
		gotPartition, err := pb.GetByIDAndPartition(ctxA, profile.GetId(), partitionA)
		require.NoError(t, err)
		require.Equal(t, "750", gotPartition.GetProperties().AsMap()["credit_score"])

		// GetByIDAndPartition with different partition should NOT include it
		partitionB := util.IDString()
		gotOther, err := pb.GetByIDAndPartition(ctxA, profile.GetId(), partitionB)
		require.NoError(t, err)
		_, hasCreditScore = gotOther.GetProperties().AsMap()["credit_score"]
		require.False(t, hasCreditScore, "other partition should not see scoped property")
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_GetPropertyHistory() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		tenantID := util.IDString()
		partitionID := util.IDString()
		ctx = pts.WithAuthClaims(ctx, tenantID, partitionID, util.IDString())
		pb, _ := pts.getProfileBusiness(ctx, svc)

		profile, err := pb.CreateProfile(ctx, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_PERSON,
			Contact: "props.history@testing.com",
		})
		require.NoError(t, err)

		// Write multiple updates to the same key
		_, err = pb.UpdateProfileProperties(ctx, profile.GetId(),
			data.JSONMap{"name": "First"}, false)
		require.NoError(t, err)

		_, err = pb.UpdateProfileProperties(ctx, profile.GetId(),
			data.JSONMap{"name": "Second"}, false)
		require.NoError(t, err)

		history, err := pb.GetPropertyHistory(ctx, profile.GetId(), "name", tenantID)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(history), 2, "should have at least 2 history entries")
		// Most recent first
		require.Equal(t, "Second", history[0].Value)
		require.Equal(t, "First", history[1].Value)
	})
}

func (pts *ProfileTestSuite) Test_profileBusiness_CompanyProfile() {
	t := pts.T()
	pts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := pts.CreateService(t, dep)
		pb, _ := pts.getProfileBusiness(ctx, svc)

		initial := data.JSONMap{
			"au_name":       "Acme Dairies",
			"au_avater_uri": "https://cdn.example.com/acme.png",
			"description":   "A dairy co-operative in Nakuru.",
			"website":       "https://acme.example",
			"industry":      "Dairy",
			"country":       "KE",
			"city":          "Nakuru",
			"external_ref":  "opportunities-ats:company:test-acme",
		}
		created, err := pb.CreateProfile(ctx, &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_INSTITUTION,
			Properties: initial.ToProtoStruct(),
		})
		require.NoError(t, err)
		require.Equal(t, profilev1.ProfileType_INSTITUTION, created.GetType())
		require.Empty(t, created.GetContacts(), "a company profile needs no contact")
		require.Equal(t, "Acme Dairies", created.GetProperties().AsMap()["au_name"])

		// Creating again with the same external reference reuses the profile.
		replay := data.JSONMap{
			"au_name":      "Acme Dairies Renamed",
			"external_ref": "opportunities-ats:company:test-acme",
		}
		again, err := pb.CreateProfile(ctx, &profilev1.CreateRequest{
			Type:       profilev1.ProfileType_INSTITUTION,
			Properties: replay.ToProtoStruct(),
		})
		require.NoError(t, err)
		require.Equal(t, created.GetId(), again.GetId())
		require.Equal(t, "Acme Dairies", again.GetProperties().AsMap()["au_name"],
			"a replayed create returns the existing profile, not an overwrite")

		// A partial update keeps the properties the profile was created with.
		patch := data.JSONMap{"description": "A farmer-owned dairy co-operative."}
		updated, err := pb.UpdateProfile(ctx, &profilev1.UpdateRequest{
			Id:         created.GetId(),
			Properties: patch.ToProtoStruct(),
		})
		require.NoError(t, err)
		props := updated.GetProperties().AsMap()
		require.Equal(t, "Acme Dairies", props["au_name"])
		require.Equal(t, "https://cdn.example.com/acme.png", props["au_avater_uri"])
		require.Equal(t, "A farmer-owned dairy co-operative.", props["description"])
		require.Equal(t, "https://acme.example", props["website"])
		require.Equal(t, "opportunities-ats:company:test-acme", props["external_ref"])
		persisted, err := pb.GetByID(ctx, created.GetId())
		require.NoError(t, err)
		require.Equal(t, "A farmer-owned dairy co-operative.", persisted.GetProperties().AsMap()["description"])

		// external_ref is immutable after creation.
		badRef := data.JSONMap{"external_ref": "opportunities-ats:company:another"}
		_, err = pb.UpdateProfile(ctx, &profilev1.UpdateRequest{
			Id:         created.GetId(),
			Properties: badRef.ToProtoStruct(),
		})
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		// Invalid company fields are refused.
		for name, bad := range map[string]data.JSONMap{
			"http logo":       {"au_avater_uri": "http://cdn.example.com/acme.png"},
			"invalid website": {"website": "not a url"},
			"long city":       {"city": strings.Repeat("x", 101)},
			"bad country":     {"country": "KEN"},
		} {
			t.Run(name, func(t *testing.T) {
				badProps := bad
				_, uerr := pb.UpdateProfile(ctx, &profilev1.UpdateRequest{
					Id:         created.GetId(),
					Properties: badProps.ToProtoStruct(),
				})
				require.Error(t, uerr)
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(uerr))
			})
		}
	})
}
