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
	"testing"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"buf.build/go/protovalidate"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/service/authz"
)

// TestEnsureBotProfile_OnlyTheGrantedAccountMayCall runs EnsureBotProfile
// through the production interceptor chain and Keto OPL: an account granted
// bot_profile_ensure creates the bot profile once; a platform service
// holding the whole service role, and a partition owner and admin, are
// refused.
func (s *ProfileChangeSuite) TestEnsureBotProfile_OnlyTheGrantedAccountMayCall() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()

		tenancy := f.addServiceAccount(ctx, f.homeTenant, f.homePart, security.ConstantSystemInternalRole)
		f.grant(ctx, f.homeTenant, f.homePart, tenancy.profileID, authz.RoleService,
			[]string{authz.PermissionBotProfileEnsure})
		owner := f.addPerson(ctx, util.IDString(), f.homeTenant, f.homePart, authz.RoleOwner)
		admin := f.addPerson(ctx, util.IDString(), f.homeTenant, f.homePart, authz.RoleAdmin)

		id := util.IDString()
		request := &profilev1.EnsureBotProfileRequest{
			Id:       id,
			ClientId: "service-payment-dodo",
			Name:     "service_payment_dodo",
		}

		for name, caller := range map[string]principal{
			"service role without the grant": f.service,
			"partition owner":                owner,
			"partition admin":                admin,
		} {
			_, err := f.client.EnsureBotProfile(f.as(ctx, caller), request)
			require.Error(t, err, name)
			assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), name)
		}

		created, err := f.client.EnsureBotProfile(f.as(ctx, tenancy), request)
		require.NoError(t, err)
		assert.True(t, created.GetCreated())
		assert.Equal(t, id, created.GetData().GetId())
		assert.Equal(t, profilev1.ProfileType_BOT, created.GetData().GetType())

		again, err := f.client.EnsureBotProfile(f.as(ctx, tenancy), request)
		require.NoError(t, err)
		assert.False(t, again.GetCreated(), "a second call finds the profile")

		// The legacy synchronise_partitions id is accepted by the business
		// layer and by the EnsureBotProfileRequest.id pattern in
		// proto/profile. The handler validates requests against the
		// descriptor in the BSR-generated stubs in go.mod, which refuse the id
		// until they are regenerated from the updated proto. The expected
		// outcome follows the stubs, so this test holds before and after that
		// bump.
		legacy := &profilev1.EnsureBotProfileRequest{
			Id: "synchronise_partitions", ClientId: "synchronise-partitions", Name: "synchronise_partitions",
		}
		legacyResp, err := f.client.EnsureBotProfile(f.as(ctx, tenancy), legacy)
		if stubErr := protovalidate.Validate(legacy); stubErr != nil {
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err),
				"stubs that predate the legacy id refuse it over RPC")
			assert.Contains(t, err.Error(), "does not match regex pattern",
				"the stubs' proto validation rule is what refuses the legacy id")
		} else {
			require.NoError(t, err, "stubs that carry the legacy id accept it over RPC")
			assert.Equal(t, "synchronise_partitions", legacyResp.GetData().GetId())
			assert.Equal(t, profilev1.ProfileType_BOT, legacyResp.GetData().GetType())
		}

		_, err = f.client.EnsureBotProfile(f.as(ctx, tenancy), &profilev1.EnsureBotProfileRequest{
			Id: "other_bot", ClientId: "other-bot", Name: "other_bot",
		})
		require.Error(t, err)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "an underscore id is refused")

		_, err = f.client.EnsureBotProfile(f.as(ctx, tenancy), &profilev1.EnsureBotProfileRequest{
			Id: f.victim.profileID, ClientId: "squatter", Name: "squatter",
		})
		require.Error(t, err)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "a person's id is refused")
	})
}
