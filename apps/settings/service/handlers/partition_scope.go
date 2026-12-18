package handlers

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
)

// newPartitionScopeInterceptor binds every storage operation of a request to
// the one tenant and partition its permissions are checked on: the caller's
// own or, for a service account, the one its request names. It replaces the
// binding of Frame's claims interceptor, which is wider for service accounts
// and for tokens that list several partitions, and it refuses a request that
// has no complete tenancy.
//
// It must run after authentication. Work that spans partitions does not come
// through the API: it states its scope with a tenancy.SystemPrincipal, as the
// setup steps and secrets.Box do.
func newPartitionScopeInterceptor() connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			claims := security.ClaimsFromContext(ctx)
			scope := (&tenancy.Claims{
				TenantID:     claims.GetTenantID(),
				PartitionIDs: []string{claims.GetPartitionID()},
				AccessID:     claims.GetAccessID(),
			}).Normalize()
			if scope.TenantID == "" || len(scope.PartitionIDs) == 0 {
				return connect.NewError(connect.CodePermissionDenied, "a tenant and a partition are required")
			}
			return next(tenancy.WithClaims(ctx, scope), spec, stream)
		}
	}
}
