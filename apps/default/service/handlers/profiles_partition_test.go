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
	}
	claims.Subject = subject
	return claims.ClaimsToContext(ctx)
}

// TestSelfReadAcrossPartitions reproduces a first sign-in to a product SPA:
// the authentication service creates the person in its home partition, then
// the user's token names the product partition. The user must read their
// own profile; a stranger in that partition must still be refused.
func (s *ProfilePartitionSuite) TestSelfReadAcrossPartitions() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		cfg, ok := svc.Config().(*config.ProfileConfig)
		require.True(t, ok)

		server := handlers.NewProfileServer(ctx, svc, testDEK(t, cfg), s.GetNotificationCli(t),
			s.FunctionChecker, tests.NewTestDeriver(t))

		homeTenant, homePartition := util.IDString(), util.IDString()
		serviceID := "svc-" + util.RandomAlphaNumericString(8)
		serviceCtx := bindLikeInterceptor(internalServiceClaims(ctx, homeTenant, homePartition, serviceID), t)
		s.SeedTenantRole(serviceCtx, svc, homeTenant, homePartition, serviceID, authz.RoleService)

		contact := strings.ToLower(util.RandomAlphaNumericString(10)) + "@partition.testing.com"
		created, err := server.Create(serviceCtx, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_PERSON,
			Contact: contact,
		})
		require.NoError(t, err)
		profileID := created.GetData().GetId()
		require.NotEmpty(t, profileID)

		testCases := []struct {
			name      string
			tenantID  string
			partition string
		}{
			{name: "product partition of the same tenant", tenantID: homeTenant, partition: util.IDString()},
			{name: "partition of another tenant", tenantID: util.IDString(), partition: util.IDString()},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				userCtx := bindLikeInterceptor(s.WithAuthClaims(ctx, tc.tenantID, tc.partition, profileID), t)

				own, getErr := server.GetById(userCtx, &profilev1.GetByIdRequest{Id: profileID})
				require.NoError(t, getErr, "a user must read their own profile from any partition")
				assert.Equal(t, profileID, own.GetData().GetId())
				assert.Equal(t, profilev1.ProfileType_PERSON, own.GetData().GetType())
				require.Len(t, own.GetData().GetContacts(), 1, "own contacts are part of the profile")
				assert.Equal(t, contact, own.GetData().GetContacts()[0].GetDetail())

				strangerID := "stranger-" + util.RandomAlphaNumericString(6)
				strangerCtx := bindLikeInterceptor(s.WithAuthClaims(ctx, tc.tenantID, tc.partition, strangerID), t)
				_, getErr = server.GetById(strangerCtx, &profilev1.GetByIdRequest{Id: profileID})
				require.Error(t, getErr)
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(getErr))
			})
		}
	})
}
