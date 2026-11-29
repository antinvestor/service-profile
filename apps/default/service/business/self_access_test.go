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
	"testing"

	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/stretchr/testify/assert"

	"github.com/antinvestor/service-profile/apps/default/service/business"
)

func TestSelfAccessContext(t *testing.T) {
	claimsCtx := func(sub, tenantID, partitionID string, roles []string, ext map[string]any) context.Context {
		claims := &security.AuthenticationClaims{
			TenantID: tenantID, PartitionID: partitionID, Roles: roles, Ext: ext,
		}
		claims.Subject = sub
		return claims.ClaimsToContext(context.Background())
	}
	person := func(sub string) context.Context { return claimsCtx(sub, "t", "p", []string{"user"}, nil) }

	testCases := []struct {
		name     string
		ctx      context.Context
		target   string
		self     bool
		elevated bool
	}{
		{name: "person addressing itself", ctx: person("p1"), target: "p1", self: true, elevated: true},
		{name: "person addressing another profile", ctx: person("p1"), target: "p2"},
		{name: "empty target never matches", ctx: person(""), target: ""},
		{name: "no claims", ctx: context.Background(), target: "p1"},
		{name: "internal service account", target: "p1",
			ctx: claimsCtx("p1", "t", "p", []string{"internal"}, nil)},
		{name: "external service account", target: "p1",
			ctx: claimsCtx("p1", "t", "p", []string{"External"}, nil)},
		{name: "token carrying service_account_id", target: "p1",
			ctx: claimsCtx("p1", "t", "p", []string{"user"}, map[string]any{"service_account_id": "sa1"})},
		{name: "person without tenant is not elevated", target: "p1", self: true,
			ctx: claimsCtx("p1", "", "p", []string{"user"}, nil)},
		{name: "person without partition is not elevated", target: "p1", self: true,
			ctx: claimsCtx("p1", "t", "", []string{"user"}, nil)},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.self, business.IsSelf(tc.ctx, tc.target))
			sp, ok := tenancy.SystemPrincipalFromContext(business.SelfAccessContext(tc.ctx, tc.target))
			assert.Equal(t, tc.elevated, ok)
			if tc.elevated {
				assert.True(t, sp.AllowGlobal)
				assert.Equal(t, business.SelfAccessPrincipal, sp.ServiceName,
					"the principal must carry the name allow-listed in main")
			}
		})
	}
}
