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

	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
)

// SelfAccessPrincipal is the SystemPrincipal service name under which a
// person reaches their own profile from any partition. It must be passed to
// frame.WithSystemPrincipalAllowGlobal so the elevation keeps working in
// Hybrid / FailClosed tenancy modes.
const SelfAccessPrincipal = "service_profile.self_access"

// IsSelf reports whether the caller's subject is the profile being addressed.
func IsSelf(ctx context.Context, profileID string) bool {
	if profileID == "" {
		return false
	}
	claims := security.ClaimsFromContext(ctx)
	if claims == nil {
		return false
	}
	sub, _ := claims.GetSubject()
	return sub == profileID
}

// SelfAccessContext lifts row-level tenancy for a caller acting on their own
// profile, so a person homed in one partition (where authentication created
// them) can read and update it while signed in to another. It returns ctx
// unchanged unless the caller's subject is profileID: every other caller
// stays confined to its own tenancy.
//
// Rows written under the returned context still take their tenancy from the
// caller's auth claims, so partition-scoped property entries keep the
// product partition.
func SelfAccessContext(ctx context.Context, profileID string) context.Context {
	if !IsSelf(ctx, profileID) {
		return ctx
	}
	return tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: SelfAccessPrincipal,
		Reason:      "subject accessing own profile",
		AllowGlobal: true,
	})
}
