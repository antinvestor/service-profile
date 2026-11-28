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

package repository

import (
	"context"

	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
)

// unscoped returns a context whose queries see rows of every tenancy.
//
// It is for identity data that is global by design (a person's profile,
// contacts and addresses, looked up by id or lookup token) and for global
// seed data. Authorisation of the caller stays with the handler.
//
// security.SkipTenancyChecksOnClaims alone is not enough: frame's connect
// ClaimsInterceptor binds tenancy claims before the handler runs, and the
// Postgres provider applies RLS from those bound claims, so the security
// flag set afterwards is never consulted. The bound claims are replaced
// with an explicit skip here.
func unscoped(ctx context.Context) context.Context {
	return tenancy.WithSkipEnforcement(security.SkipTenancyChecksOnClaims(ctx))
}
