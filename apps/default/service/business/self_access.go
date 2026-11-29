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

package business

import (
	"context"
	"strings"

	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
)

// SelfAccessPrincipal is the SystemPrincipal service name under which a
// person reaches their own profile from any partition. It must be passed to
// frame.WithSystemPrincipalAllowGlobal so the elevation keeps working in
// Hybrid / FailClosed tenancy modes.
const SelfAccessPrincipal = "service_profile.self_access"

// roleExternalServiceAccount is the role service-authentication stamps on
// external service-account tokens (internal ones carry frame's
// security.ConstantSystemInternalRole).
const roleExternalServiceAccount = "external"

// isServiceAccount reports whether claims come from a service account rather
// than a person. A service account's profile_id is copied from its
// service-account row and becomes the token subject, so it says nothing
// about which person is calling.
func isServiceAccount(claims *security.AuthenticationClaims) bool {
	if claims.IsInternalSystem() {
		return true
	}
	for _, role := range claims.GetRoles() {
		role = strings.TrimSpace(role)
		if strings.EqualFold(role, security.ConstantSystemInternalRole) ||
			strings.EqualFold(role, roleExternalServiceAccount) {
			return true
		}
	}
	if saID, ok := claims.Ext["service_account_id"].(string); ok && strings.TrimSpace(saID) != "" {
		return true
	}
	return false
}

// IsSelf reports whether a person (never a service account) is addressing
// their own profile. Service accounts are authorised by permission instead.
func IsSelf(ctx context.Context, profileID string) bool {
	if strings.TrimSpace(profileID) == "" {
		return false
	}
	claims := security.ClaimsFromContext(ctx)
	if claims == nil || isServiceAccount(claims) {
		return false
	}
	sub, _ := claims.GetSubject()
	return sub == profileID
}

// SelfAccessContext lifts row-level tenancy for a person acting on their own
// profile, so someone homed in one partition (where authentication created
// them) can read and update it while signed in to another. It returns ctx
// unchanged unless IsSelf holds and the token names both a tenant and a
// partition: every other caller stays confined to its own tenancy.
//
// Rows written under the returned context still take their tenancy from the
// caller's auth claims, so partition-scoped property entries keep the
// product partition.
func SelfAccessContext(ctx context.Context, profileID string) context.Context {
	if !IsSelf(ctx, profileID) {
		return ctx
	}
	claims := security.ClaimsFromContext(ctx)
	if strings.TrimSpace(claims.GetTenantID()) == "" || strings.TrimSpace(claims.GetPartitionID()) == "" {
		return ctx
	}
	return tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: SelfAccessPrincipal,
		Reason:      "subject accessing own profile",
		AllowGlobal: true,
	})
}
