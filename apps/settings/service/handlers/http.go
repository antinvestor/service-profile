package handlers

import (
	"context"
	"fmt"
	"net/http"

	"buf.build/gen/go/antinvestor/settingz/connectrpc/go/v2/settings/v1/settingsv1connect"
	settingspb "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/antinvestor/common/v3/permissions"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"
	connectInterceptors "github.com/pitabwire/frame/v3/security/interceptors/connect"

	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
)

// NewHTTPHandler serves the settings API behind its full interceptor chain:
// validation, authentication, the caller's partition scope, tenancy access and
// the permission each RPC's proto annotation asks for.
func NewHTTPHandler(
	ctx context.Context,
	svc *frame.Service,
	authenticator security.Authenticator,
	ring *secrets.KeyRing,
) (http.Handler, error) {
	auth := svc.SecurityManager().GetAuthorizer(ctx)
	tenancyAccessChecker := authorizer.NewTenancyAccessChecker(auth, authz.NamespaceTenancyAccess)

	// Build procedure map from proto annotations — no self-bypass RPCs in settings.
	sd := settingspb.File_settings_v1_settings_proto.Services().ByName("SettingsService")
	functionChecker := authorizer.NewFunctionChecker(auth, permissions.ForService(sd).Namespace)

	interceptors, err := connectInterceptors.DefaultList(
		ctx,
		authenticator,
		newPartitionScopeInterceptor(),
		connectInterceptors.NewTenancyAccessInterceptor(tenancyAccessChecker),
		connectInterceptors.NewFunctionAccessInterceptor(functionChecker, permissions.BuildProcedureMap(sd)),
	)
	if err != nil {
		return nil, fmt.Errorf("create default interceptors: %w", err)
	}

	server := connect.NewServer(interceptors...)
	settingsv1connect.RegisterSettingsServiceHandler(server, NewSettingsServer(ctx, svc, ring, functionChecker))

	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	return mux, nil
}
