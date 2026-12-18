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

package handlers

import (
	"context"

	profilepb "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/antinvestor/common/v3/permissions"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"
	connectInterceptors "github.com/pitabwire/frame/v3/security/interceptors/connect"

	"github.com/antinvestor/service-profile/apps/default/service/authz"
)

// handlerAuthorizedProcedures are authorised in the handler rather than by
// the function access interceptor: a person acting on their own profile or
// contacts needs no partition grant, and platform services are checked
// against their grant there (checkPermission).
//
//nolint:gochecknoglobals // fixed list of procedure names
var handlerAuthorizedProcedures = []string{
	"/profile.v1.ProfileService/GetById",
	"/profile.v1.ProfileService/Update",
	"/profile.v1.ProfileService/AddAddress",
	"/profile.v1.ProfileService/AddContact",
	"/profile.v1.ProfileService/RemoveContact",
	"/profile.v1.ProfileService/CreateContact",
	"/profile.v1.ProfileService/GetContacts",
	"/profile.v1.ProfileService/CreateContactVerification",
	"/profile.v1.ProfileService/CheckVerification",
	"/profile.v1.ProfileService/SearchRoster",
	"/profile.v1.ProfileService/AddRelationship",
	"/profile.v1.ProfileService/DeleteRelationship",
	"/profile.v1.ProfileService/AddRoster",
	"/profile.v1.ProfileService/RemoveRoster",
	"/profile.v1.ProfileService/ListRelationship",
	// ResolveAccounts checks account_resolve (service role only) itself.
	"/profile.v1.ProfileService/ResolveAccounts",
}

// NewServerInterceptors builds the profile service's interceptor chain:
// authentication, tenancy binding, tenancy access, function access and the
// audit interceptor, in that order. It also returns the function checker the
// handlers use for the procedures they authorise themselves.
func NewServerInterceptors(
	ctx context.Context,
	authenticator security.Authenticator,
	auth security.Authorizer,
	auditInterceptor connect.ServerInterceptor,
) ([]connect.ServerInterceptor, *authorizer.FunctionChecker, error) {
	tenancyAccessInterceptor := connectInterceptors.NewTenancyAccessInterceptor(
		authorizer.NewTenancyAccessChecker(auth, authz.NamespaceTenancyAccess),
	)

	sd := profilepb.File_profile_v1_profile_proto.Services().ByName("ProfileService")
	procMap := permissions.BuildProcedureMap(sd)
	for _, procedure := range handlerAuthorizedProcedures {
		delete(procMap, procedure)
	}

	functionChecker := authorizer.NewFunctionChecker(auth, permissions.ForService(sd).Namespace)
	functionAccessInterceptor := connectInterceptors.NewFunctionAccessInterceptor(functionChecker, procMap)

	list, err := connectInterceptors.DefaultList(
		ctx,
		authenticator,
		tenancyAccessInterceptor,
		functionAccessInterceptor,
		auditInterceptor,
	)
	if err != nil {
		return nil, nil, err
	}
	return list, functionChecker, nil
}
