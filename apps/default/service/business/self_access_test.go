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
	withSubject := func(sub string) context.Context {
		claims := &security.AuthenticationClaims{TenantID: "t", PartitionID: "p"}
		claims.Subject = sub
		return claims.ClaimsToContext(context.Background())
	}

	testCases := []struct {
		name     string
		ctx      context.Context
		target   string
		elevated bool
	}{
		{name: "subject addressing itself", ctx: withSubject("p1"), target: "p1", elevated: true},
		{name: "subject addressing another profile", ctx: withSubject("p1"), target: "p2"},
		{name: "empty target never matches", ctx: withSubject(""), target: ""},
		{name: "no claims", ctx: context.Background(), target: "p1"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.elevated, business.IsSelf(tc.ctx, tc.target))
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
