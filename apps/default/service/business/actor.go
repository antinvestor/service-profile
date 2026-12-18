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

// serviceAccountID returns the service_account_id claim, "" for a person.
func serviceAccountID(claims *security.AuthenticationClaims) string {
	if claims == nil {
		return ""
	}
	id, _ := claims.Ext["service_account_id"].(string)
	return strings.TrimSpace(id)
}

// IsPlatformService reports whether the caller is one of the platform's own
// services: an internal service account. service-authentication issues the
// internal role to service accounts only in the root tenant and always adds
// their service_account_id. Partner (external) service accounts and people
// holding the internal role are not platform services.
func IsPlatformService(ctx context.Context) bool {
	claims := security.ClaimsFromContext(ctx)
	return claims != nil && claims.IsInternalSystem() && serviceAccountID(claims) != ""
}

// LinksContactsAtOnce reports whether the caller may link a contact to a
// profile without the contact first proving control: platform services, and
// in-process callers with no claims at all (setup, seeding). Every request
// that reaches a handler carries claims.
func LinksContactsAtOnce(ctx context.Context) bool {
	return security.ClaimsFromContext(ctx) == nil || IsPlatformService(ctx)
}

// IsOwnProfile reports whether a person (never a service account) is
// addressing their own profile. Unlike IsSelf it also holds for a person
// carrying the internal role, which service-authentication gives root
// partition owners and admins.
func IsOwnProfile(ctx context.Context, profileID string) bool {
	if IsSelf(ctx, profileID) {
		return true
	}
	if strings.TrimSpace(profileID) == "" {
		return false
	}
	claims := security.ClaimsFromContext(ctx)
	if claims == nil || serviceAccountID(claims) != "" {
		return false
	}
	for _, role := range claims.GetRoles() {
		if strings.EqualFold(strings.TrimSpace(role), roleExternalServiceAccount) {
			return false
		}
	}
	sub, _ := claims.GetSubject()
	return sub == profileID
}

// OwnerLookupContext lets a person read a contact, verification, roster
// entry or relationship whatever partition it is stored in, so its owner
// can be compared with the caller before anything changes. Only the
// authorisation read may use it; every other caller keeps its own tenancy.
func OwnerLookupContext(ctx context.Context) context.Context {
	claims := security.ClaimsFromContext(ctx)
	if claims == nil || isServiceAccount(claims) ||
		strings.TrimSpace(claims.GetTenantID()) == "" || strings.TrimSpace(claims.GetPartitionID()) == "" {
		return ctx
	}
	return tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: SelfAccessPrincipal,
		Reason:      "resolve the owner before a self-service change",
		AllowGlobal: true,
	})
}
