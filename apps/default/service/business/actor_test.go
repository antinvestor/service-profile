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

func TestCallerKinds(t *testing.T) {
	ctxWith := func(c *security.AuthenticationClaims) context.Context {
		return c.ClaimsToContext(context.Background())
	}
	claims := func(sub string, roles []string, ext map[string]any) *security.AuthenticationClaims {
		c := &security.AuthenticationClaims{TenantID: "t", PartitionID: "p", Roles: roles, Ext: ext}
		c.Subject = sub
		return c
	}
	sa := map[string]any{"service_account_id": "sa1"}

	testCases := []struct {
		name     string
		ctx      context.Context
		platform bool
		own      bool
		elevated bool
	}{
		{name: "person", ctx: ctxWith(claims("p1", []string{"user"}, nil)), own: true, elevated: true},
		{name: "internal service account", ctx: ctxWith(claims("p1", []string{"internal"}, sa)), platform: true},
		{name: "internal role in other casing", ctx: ctxWith(claims("p1", []string{"Internal"}, sa)), platform: true},
		{name: "internal role carried in ext", platform: true,
			ctx: ctxWith(claims("p1", nil, map[string]any{"roles": []any{"internal"}, "service_account_id": "sa1"}))},
		{name: "person holding the internal role", ctx: ctxWith(claims("p1", []string{"internal"}, nil)), own: true},
		{name: "empty service_account_id", own: true,
			ctx: ctxWith(claims("p1", []string{"internal"}, map[string]any{"service_account_id": " "}))},
		{name: "non-string service_account_id", own: true,
			ctx: ctxWith(claims("p1", []string{"internal"}, map[string]any{"service_account_id": 7}))},
		{name: "external service account", ctx: ctxWith(claims("p1", []string{"external"}, sa))},
		{name: "external role without service_account_id", ctx: ctxWith(claims("p1", []string{"external"}, nil))},
		{name: "no claims", ctx: context.Background()},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.platform, business.IsPlatformService(tc.ctx), "platform service")
			assert.Equal(t, tc.platform, business.IsInternalCaller(tc.ctx), "internal caller")
			assert.Equal(t, tc.own, business.IsOwnProfile(tc.ctx, "p1"), "own profile")
			assert.False(t, business.IsOwnProfile(tc.ctx, "p2"), "another profile")
			assert.False(t, business.IsOwnProfile(tc.ctx, ""), "empty profile id")
			_, elevated := tenancy.SystemPrincipalFromContext(business.OwnerLookupContext(tc.ctx))
			assert.Equal(t, tc.elevated, elevated, "owner lookup elevation")
		})
	}
}
