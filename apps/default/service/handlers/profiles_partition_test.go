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

package handlers_test

import (
	"context"
	"strings"
	"testing"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/authz"
	"github.com/antinvestor/service-profile/apps/default/service/handlers"
	"github.com/antinvestor/service-profile/apps/default/tests"
)

type ProfilePartitionSuite struct {
	tests.ProfileBaseTestSuite
}

func TestProfilePartitionSuite(t *testing.T) {
	suite.Run(t, new(ProfilePartitionSuite))
}

// bindLikeInterceptor binds tenancy claims exactly as frame's connect
// ClaimsInterceptor does before any handler runs in production. Without
// it the datastore derives tenancy lazily from the auth claims, which hides
// the production behaviour where repository-level skips are ignored.
func bindLikeInterceptor(ctx context.Context, t *testing.T) context.Context {
	t.Helper()
	bound, err := tenancy.NewClaimsBinder(false).Bind(ctx)
	require.NoError(t, err)
	return bound
}

// internalServiceClaims mirrors the authentication service bot's JWT: a
// system_internal principal homed in its own (root) partition.
func internalServiceClaims(ctx context.Context, tenantID, partitionID, subject string) context.Context {
	claims := &security.AuthenticationClaims{
		TenantID:    tenantID,
		PartitionID: partitionID,
		Roles:       []string{security.ConstantSystemInternalRole},
		Ext:         map[string]any{"service_account_id": "sa-" + subject},
	}
	claims.Subject = subject
	return claims.ClaimsToContext(ctx)
}

// partitionFixture is a person created by the authentication service bot
// in its home tenancy, as on a first sign-in.
type partitionFixture struct {
	server     *handlers.ProfileServer
	ctx        context.Context
	serviceCtx context.Context
	homeTenant string
	homePart   string
	victim     *profilev1.ProfileObject
	contact    string
}

func (s *ProfilePartitionSuite) newPartitionFixture(t *testing.T, dep *definition.DependencyOption) *partitionFixture {
	ctx, svc := s.CreateService(t, dep)
	cfg, ok := svc.Config().(*config.ProfileConfig)
	require.True(t, ok)

	server := handlers.NewProfileServer(ctx, svc, testDEK(t, cfg), s.GetNotificationCli(t),
		s.FunctionChecker, tests.NewTestDeriver(t))

	homeTenant, homePart := util.IDString(), util.IDString()
	serviceID := "svc-" + util.RandomAlphaNumericString(8)
	serviceCtx := bindLikeInterceptor(internalServiceClaims(ctx, homeTenant, homePart, serviceID), t)
	s.SeedTenantRole(serviceCtx, svc, homeTenant, homePart, serviceID, authz.RoleService)

	contact := strings.ToLower(util.RandomAlphaNumericString(10)) + "@partition.testing.com"
	created, err := server.Create(serviceCtx, &profilev1.CreateRequest{
		Type:    profilev1.ProfileType_PERSON,
		Contact: contact,
	})
	require.NoError(t, err)
	require.NotEmpty(t, created.GetData().GetId())

	return &partitionFixture{
		server: server, ctx: ctx, serviceCtx: serviceCtx,
		homeTenant: homeTenant, homePart: homePart,
		victim: created.GetData(), contact: contact,
	}
}

// TestSelfAccessAcrossPartitions: the person's token names a product
// partition, not the one the profile was created in. They must still read
// their own profile (contacts and accounts included) and update it.
func (s *ProfilePartitionSuite) TestSelfAccessAcrossPartitions() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newPartitionFixture(t, dep)
		profileID := f.victim.GetId()

		testCases := []struct {
			name      string
			tenantID  string
			partition string
		}{
			{name: "product partition of the same tenant", tenantID: f.homeTenant, partition: util.IDString()},
			{name: "partition of another tenant", tenantID: util.IDString(), partition: util.IDString()},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				userCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, tc.tenantID, tc.partition, profileID), t)

				own, err := f.server.GetById(userCtx, &profilev1.GetByIdRequest{Id: profileID})
				require.NoError(t, err, "a user must read their own profile from any partition")
				assert.Equal(t, profileID, own.GetData().GetId())
				assert.Equal(t, profilev1.ProfileType_PERSON, own.GetData().GetType())
				require.Len(t, own.GetData().GetContacts(), 1, "own contacts are part of the profile")
				assert.Equal(t, f.contact, own.GetData().GetContacts()[0].GetDetail())
				assert.Len(t, own.GetData().GetAccounts(), 1, "own accounts are part of the profile")

				name := "Self " + util.RandomAlphaNumericString(6)
				props, err := structpb.NewStruct(map[string]any{"name": name})
				require.NoError(t, err)
				updated, err := f.server.Update(userCtx, &profilev1.UpdateRequest{Id: profileID, Properties: props})
				require.NoError(t, err)
				assert.Equal(t, name, updated.GetData().GetProperties().AsMap()["name"])

				// The write reached the stored profile, not just the response.
				home, err := f.server.GetById(f.serviceCtx, &profilev1.GetByIdRequest{Id: profileID})
				require.NoError(t, err)
				assert.Equal(t, name, home.GetData().GetProperties().AsMap()["name"])

				strangerID := "stranger-" + util.RandomAlphaNumericString(6)
				strangerCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, tc.tenantID, tc.partition, strangerID), t)
				_, err = f.server.GetById(strangerCtx, &profilev1.GetByIdRequest{Id: profileID})
				require.Error(t, err)
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			})
		}
	})
}

// TestForeignTenantCannotReachProfile: holding roles in another tenant grants
// nothing on a profile that tenant does not hold. Every read must miss and
// every write must fail without touching the profile.
func (s *ProfilePartitionSuite) TestForeignTenantCannotReachProfile() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newPartitionFixture(t, dep)
		victimID := f.victim.GetId()
		require.Len(t, f.victim.GetContacts(), 1)
		require.NotEmpty(t, f.victim.GetHandle())

		foreignTenant, foreignPart := util.IDString(), util.IDString()

		member := "member-" + util.RandomAlphaNumericString(6)
		memberCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, foreignTenant, foreignPart, member), t)
		s.SeedTenantRole(memberCtx, f.server.Service, foreignTenant, foreignPart, member, authz.RoleMember)

		admin := "admin-" + util.RandomAlphaNumericString(6)
		adminCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, foreignTenant, foreignPart, admin), t)
		s.SeedTenantRole(adminCtx, f.server.Service, foreignTenant, foreignPart, admin, authz.RoleAdmin)

		reads := []struct {
			name string
			ctx  context.Context
			call func(ctx context.Context) (string, error)
		}{
			{name: "GetById by member", ctx: memberCtx, call: func(ctx context.Context) (string, error) {
				r, err := f.server.GetById(ctx, &profilev1.GetByIdRequest{Id: victimID})
				return r.GetData().GetId(), err
			}},
			{name: "GetByContact by member", ctx: memberCtx, call: func(ctx context.Context) (string, error) {
				r, err := f.server.GetByContact(ctx, &profilev1.GetByContactRequest{Contact: f.contact})
				return r.GetData().GetId(), err
			}},
			{name: "GetByHandle by member", ctx: memberCtx, call: func(ctx context.Context) (string, error) {
				r, err := f.server.GetByHandle(ctx, &profilev1.GetByHandleRequest{Handle: f.victim.GetHandle()})
				return r.GetData().GetId(), err
			}},
			{name: "GetContacts by admin", ctx: adminCtx, call: func(ctx context.Context) (string, error) {
				r, err := f.server.GetContacts(ctx, &profilev1.GetContactsRequest{
					Ids: []string{f.victim.GetContacts()[0].GetId()},
				})
				if len(r.GetData()) > 0 {
					return r.GetData()[0].GetId(), err
				}
				return "", err
			}},
			{name: "GetByIDAndPartition by admin", ctx: adminCtx, call: func(ctx context.Context) (string, error) {
				r, err := f.server.GetByIDAndPartition(ctx, &profilev1.GetByIDAndPartitionRequest{
					Id: victimID, PartitionId: f.homePart,
				})
				return r.GetData().GetId(), err
			}},
			{name: "PropertyHistory by admin", ctx: adminCtx, call: func(ctx context.Context) (string, error) {
				r, err := f.server.PropertyHistory(ctx, &profilev1.PropertyHistoryRequest{Id: victimID, Key: "src"})
				if len(r.GetEntries()) > 0 {
					return victimID, err
				}
				return "", err
			}},
		}
		for _, rc := range reads {
			t.Run(rc.name, func(t *testing.T) {
				got, err := rc.call(rc.ctx)
				assert.Empty(t, got, "foreign tenant must not see the profile (err=%v)", err)
			})
		}

		evil := strings.ToLower(util.RandomAlphaNumericString(10)) + "@attacker.testing.com"
		_, err := f.server.AddContact(adminCtx, &profilev1.AddContactRequest{Id: victimID, Contact: evil})
		require.Error(t, err, "foreign admin must not add a contact to the profile")
		_, err = f.server.GetByContact(f.serviceCtx, &profilev1.GetByContactRequest{Contact: evil})
		require.Error(t, err, "the injected contact must not resolve to anyone")

		_, err = f.server.AddAddress(adminCtx, &profilev1.AddAddressRequest{
			Id: victimID, Address: &profilev1.AddressObject{Name: "evil", Country: "KEN", City: "Nairobi"},
		})
		require.Error(t, err, "foreign admin must not add an address to the profile")

		props, err := structpb.NewStruct(map[string]any{"name": "PWNED"})
		require.NoError(t, err)
		_, err = f.server.Update(adminCtx, &profilev1.UpdateRequest{Id: victimID, Properties: props})
		require.Error(t, err, "foreign admin must not update the profile")

		after, err := f.server.GetById(f.serviceCtx, &profilev1.GetByIdRequest{Id: victimID})
		require.NoError(t, err)
		assert.NotEqual(t, "PWNED", after.GetData().GetProperties().AsMap()["name"])
		assert.Len(t, after.GetData().GetContacts(), 1)
		assert.Empty(t, after.GetData().GetAddresses())
	})
}

// serviceAccountClaims mirrors a service-account access token after frame's
// JWT authenticator: wire sub is the client id, the token hook copies the
// service account's profile_id, and NormalizeIdentity makes it the subject.
// The profile_id is whatever the service-account row holds, so it must never
// be taken as proof of being that person.
func serviceAccountClaims(
	ctx context.Context, tenantID, partitionID, profileID string, roles []string, ext map[string]any,
) context.Context {
	claims := &security.AuthenticationClaims{
		TenantID:    tenantID,
		PartitionID: partitionID,
		Roles:       roles,
		ProfileID:   profileID,
		Ext:         ext,
	}
	claims.Subject = "client-" + util.RandomAlphaNumericString(8)
	claims.NormalizeIdentity()
	return claims.ClaimsToContext(ctx)
}

// TestServiceAccountCannotImpersonateProfile: a service account whose
// profile_id names someone else's profile gains neither the self-access
// elevation nor the self permission bypass, in another tenant or in the
// profile's own tenancy.
func (s *ProfilePartitionSuite) TestServiceAccountCannotImpersonateProfile() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newPartitionFixture(t, dep)
		victimID := f.victim.GetId()
		foreignTenant, foreignPart := util.IDString(), util.IDString()

		saID := map[string]any{"service_account_id": util.IDString()}
		testCases := []struct {
			name     string
			tenantID string
			part     string
			roles    []string
			ext      map[string]any
		}{
			{name: "external SA of another tenant", tenantID: foreignTenant, part: foreignPart,
				roles: []string{"external"}, ext: saID},
			{name: "internal SA of another tenant", tenantID: foreignTenant, part: foreignPart,
				roles: []string{security.ConstantSystemInternalRole}, ext: saID},
			{name: "SA marked only by service_account_id", tenantID: foreignTenant, part: foreignPart,
				roles: []string{"user"}, ext: saID},
			{name: "external SA without service_account_id", tenantID: foreignTenant, part: foreignPart,
				roles: []string{"external"}},
			{name: "external SA in the profile's own tenancy", tenantID: f.homeTenant, part: f.homePart,
				roles: []string{"external"}, ext: saID},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				saCtx := bindLikeInterceptor(
					serviceAccountClaims(f.ctx, tc.tenantID, tc.part, victimID, tc.roles, tc.ext), t)

				got, err := f.server.GetById(saCtx, &profilev1.GetByIdRequest{Id: victimID})
				require.Error(t, err, "service account read the profile through its profile_id claim")
				assert.Empty(t, got.GetData().GetId())

				props, err := structpb.NewStruct(map[string]any{"name": "PWNED"})
				require.NoError(t, err)
				_, err = f.server.Update(saCtx, &profilev1.UpdateRequest{Id: victimID, Properties: props})
				require.Error(t, err, "service account updated the profile through its profile_id claim")

				evil := strings.ToLower(util.RandomAlphaNumericString(10)) + "@sa.testing.com"
				_, err = f.server.AddContact(saCtx, &profilev1.AddContactRequest{Id: victimID, Contact: evil})
				require.Error(t, err, "service account added a contact through its profile_id claim")

				home, err := f.server.GetById(f.serviceCtx, &profilev1.GetByIdRequest{Id: victimID})
				require.NoError(t, err)
				assert.NotEqual(t, "PWNED", home.GetData().GetProperties().AsMap()["name"])
				assert.Len(t, home.GetData().GetContacts(), 1)
			})
		}
	})
}
