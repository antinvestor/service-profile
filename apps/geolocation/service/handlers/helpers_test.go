package handlers //nolint:testpackage // tests access unexported handler helpers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	geolocationv1 "github.com/antinvestor/service-profile/geolocation/v1"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/geolocation/v1/geolocationv1connect"

	"github.com/antinvestor/service-profile/opl"
)

func TestCleanErrAndValidationHelpers(t *testing.T) {
	t.Parallel()

	server := &GeolocationServer{}
	ctx := context.Background()

	require.True(t, isValidationError(errors.New("invalid route name")))
	require.True(t, isValidationError(errors.New("owner_id is required")))
	require.False(t, isValidationError(nil))
	require.False(t, isValidationError(errors.New("boom")))

	require.Equal(t, connect.CodeNotFound, connect.CodeOf(server.cleanErr(ctx, gorm.ErrRecordNotFound)))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(server.cleanErr(ctx, errors.New("route not found"))))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(server.cleanErr(ctx, errors.New("invalid area name"))))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(server.cleanErr(ctx, errors.New("boom"))))
}

func TestRateLimiterHelpers(t *testing.T) {
	t.Parallel()

	rl := &rateLimiter{
		buckets: map[string]*bucket{},
		cfg: RateLimiterConfig{
			RequestsPerWindow: 2,
			WindowDuration:    time.Second,
			CleanupInterval:   time.Millisecond,
		},
		trustedNets: parseTrustedProxies([]string{"203.0.113.0/24", "2001:db8::1", "bad-entry"}),
	}

	require.Len(t, rl.trustedNets, 2)
	require.True(t, rl.isTrustedProxy(parseTrustedProxies([]string{"203.0.113.10"})[0].IP))
	require.Equal(t, "203.0.113.4", extractIPFromAddr("203.0.113.4:8080"))
	require.Equal(t, "invalid-addr", extractIPFromAddr("invalid-addr"))

	require.True(t, rl.allow("198.51.100.10"))
	require.True(t, rl.allow("198.51.100.10"))
	require.False(t, rl.allow("198.51.100.10"))

	rl.buckets["stale"] = &bucket{tokens: 1, lastReset: time.Now().Add(-3 * time.Second)}
	rl.lastSweep = time.Time{}
	rl.mu.Lock()
	rl.sweepStaleLocked(time.Now())
	rl.mu.Unlock()
	_, exists := rl.buckets["stale"]
	require.False(t, exists)

	require.Equal(t, "198.51.100.1", extractRightmostUntrustedIP(
		"198.51.100.1, 203.0.113.5, 203.0.113.6",
		rl,
	))
	require.Equal(t, "203.0.113.5", extractRightmostUntrustedIP("203.0.113.5, 203.0.113.6", rl))
	require.Equal(t, "bad-ip", extractRightmostUntrustedIP("bad-ip", rl))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.9:1234"
	req.Header.Set("X-Forwarded-For", "198.51.100.7, 203.0.113.8")
	require.Equal(t, "198.51.100.7", rl.extractClientIP(req))

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.9:1234"
	req.Header.Set("X-Forwarded-For", "192.0.2.10")
	require.Equal(t, "198.51.100.9", rl.extractClientIP(req))
}

// TestInlinePermissionChecksAreDeclaredInOPL guards against an inline check
// naming a permission that the proto manifest or the generated OPL lacks:
// Keto rejects an unknown relation, which surfaces as Internal instead of
// PermissionDenied.
func TestInlinePermissionChecksAreDeclaredInOPL(t *testing.T) {
	t.Parallel()

	inline := []string{
		geolocationv1connect.GeolocationServiceIngestLocationsProcedure,
		geolocationv1connect.GeolocationServiceCreateAreaProcedure,
		geolocationv1connect.GeolocationServiceGetSubjectRouteAssignmentsProcedure,
		geolocationv1connect.GeolocationServiceGetTrackProcedure,
		geolocationv1connect.GeolocationServiceGetSubjectEventsProcedure,
		geolocationv1connect.GeolocationServiceGetNearbySubjectsProcedure,
		geolocationv1connect.GeolocationServiceGetAreaSubjectsProcedure,
	}
	for _, procedure := range inline {
		perms := procedurePermissions[procedure]
		require.NotEmpty(t, perms, "%s declares no permissions", procedure)
		for _, perm := range perms {
			require.Contains(t, opl.Geolocation, "\n    "+perm+": (ctx: Context)",
				"%s requires %q which the service_geolocation OPL does not permit", procedure, perm)
		}
	}

	server := &GeolocationServer{}
	err := server.requirePermissions(context.Background(), "/geolocation.v1.GeolocationService/Unknown")
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err), "undeclared procedure must fail closed")
}

// TestCrossSubjectReadPermissionsAreAdminOnly pins the role bindings for the
// permissions that expose another subject's location data: only owner, admin
// and service may hold them through a role. location_ingest is included
// because a caller needs it only to write points under another subject's id
// (self-ingest skips the check). It also pins which permission each read RPC
// declares, so data-free reads stay on area_view / route_definition_view.
func TestCrossSubjectReadPermissionsAreAdminOnly(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{"nearby_view"},
		procedurePermissions[geolocationv1connect.GeolocationServiceGetNearbySubjectsProcedure])
	require.Equal(t, []string{"area_subjects_view"},
		procedurePermissions[geolocationv1connect.GeolocationServiceGetAreaSubjectsProcedure])
	require.Equal(t, []string{"area_view"},
		procedurePermissions[geolocationv1connect.GeolocationServiceGetNearbyAreasProcedure])
	require.Equal(t, []string{"route_definition_view"},
		procedurePermissions[geolocationv1connect.GeolocationServiceGetRouteProcedure])
	require.Equal(t, []string{"route_definition_view"},
		procedurePermissions[geolocationv1connect.GeolocationServiceSearchRoutesProcedure])

	for _, perm := range []string{
		"track_view", "nearby_view", "route_view", "area_subjects_view", "location_ingest",
	} {
		start := strings.Index(opl.Geolocation, "\n    "+perm+": (ctx: Context)")
		require.NotEqual(t, -1, start, "%s missing from OPL", perm)
		body, _, found := strings.Cut(opl.Geolocation[start:], "),\n")
		require.True(t, found, "%s permit is not terminated", perm)

		for _, role := range []string{"owner", "admin", "service"} {
			require.Contains(t, body, "this.related."+role+".includes", "%s must be granted to %s", perm, role)
		}
		for _, role := range []string{"member", "viewer", "operator"} {
			require.NotContains(t, body, "this.related."+role+".includes", "%s must not be granted to %s", perm, role)
		}
	}
}

type stubRetention struct {
	calls atomic.Int32
}

func (s *stubRetention) RunRetention(context.Context) error {
	s.calls.Add(1)
	return nil
}

func (s *stubRetention) EnsurePartitions(context.Context) error { return nil }

type stubCatchup struct {
	calls atomic.Int32
}

func (s *stubCatchup) RunCatchup(context.Context) error {
	s.calls.Add(1)
	return nil
}

func TestRunScheduledJobRunsOnePass(t *testing.T) {
	t.Parallel()

	retention := &stubRetention{}
	catchup := &stubCatchup{}
	server := (&GeolocationServer{}).WithScheduledJobs(retention, catchup)

	_, err := server.RunScheduledJob(t.Context(), &geolocationv1.RunScheduledJobRequest{
		Job: geolocationv1.ScheduledJob_SCHEDULED_JOB_RETENTION,
	})
	require.NoError(t, err)
	_, err = server.RunScheduledJob(t.Context(), &geolocationv1.RunScheduledJobRequest{
		Job: geolocationv1.ScheduledJob_SCHEDULED_JOB_CATCHUP,
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), retention.calls.Load())
	require.Equal(t, int32(1), catchup.calls.Load())

	_, err = server.RunScheduledJob(t.Context(), &geolocationv1.RunScheduledJobRequest{})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
