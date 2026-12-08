// Package trustage registers geolocation's schedules with the platform
// scheduler during setup. Trustage fires each schedule and calls
// RunScheduledJob. The service does not run a timer of its own.
//
// The registration shape matches service-fintech pkg/trustage.SyncWorkflows:
// workflow documents, ${SERVICE_ENDPOINT} replaced with this service's
// address, then client/workflows.SyncFromFS. CreateWorkflow is idempotent
// by document, so a second setup updates in place instead of duplicating.
package trustage

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing/fstest"
	"time"

	"github.com/antinvestor/common/v3"
	"github.com/antinvestor/common/v3/connection"
	"github.com/antinvestor/common/v3/servicecatalog"
	"github.com/antinvestor/service-trustage/client/workflows"
	"github.com/antinvestor/service-trustage/gen/go/workflow/v1/workflowv1connect"
	"github.com/pitabwire/util"
)

// StepName is the setup step that registers the schedules.
const StepName = "workflows"

const (
	serviceName           = "service-geolocation"
	endpointPlaceholder   = "${SERVICE_ENDPOINT}"
	retentionPlaceholder  = "${RETENTION_CRON}"
	catchupPlaceholder    = "${CATCHUP_CRON}"
	defaultTrustageURL    = "http://service-trustage.trustage.svc:80"
	trustageGatewayPath   = "/trustage"
	defaultRetentionEvery = 24 * time.Hour
	defaultCatchupEvery   = 5 * time.Minute
)

//go:embed workflows/*.json
var workflowFiles embed.FS

// Sync registers the retention and catch-up schedules. required makes a
// missing Trustage URL or a failed sync fail the setup job. Otherwise a
// local setup with no Trustage URL skips registration.
func Sync(ctx context.Context, cfg any, retentionEvery, catchupEvery time.Duration, required bool) error {
	trustageURL := strings.TrimSpace(os.Getenv("TRUSTAGE_URL"))
	if trustageURL == "" {
		trustageURL = strings.TrimSpace(os.Getenv("TRUSTAGE_SERVICE_URI"))
	}
	if trustageURL == "" {
		if !required {
			util.Log(ctx).Info("trustage workflow sync skipped: no endpoint configured")
			return nil
		}
		trustageURL = defaultTrustageURL
		if base := strings.TrimRight(strings.TrimSpace(os.Getenv("OAUTH2_AUDIENCE_BASE_URL")), "/"); base != "" {
			trustageURL = base + trustageGatewayPath
		}
	}

	cli, err := connection.NewServiceClient(ctx, cfg, common.ServiceTarget{
		Endpoint:  trustageURL,
		ServiceID: servicecatalog.ServiceTrustage,
	}, workflowv1connect.NewWorkflowServiceClient)
	if err != nil {
		return fmt.Errorf("trustage workflow client: %w", err)
	}
	return SyncWithClient(ctx, cli, SelfEndpoint(), retentionEvery, catchupEvery)
}

// SyncWithClient registers the embedded workflows through cli.
func SyncWithClient(
	ctx context.Context,
	cli workflows.WorkflowClient,
	endpoint string,
	retentionEvery, catchupEvery time.Duration,
) error {
	docs, err := documents(endpoint, retentionEvery, catchupEvery)
	if err != nil {
		return err
	}
	if err = workflows.SyncFromFS(ctx, cli, docs); err != nil {
		return fmt.Errorf("sync trustage workflows: %w", err)
	}
	return nil
}

// SelfEndpoint is the base URL Trustage calls this service on.
func SelfEndpoint() string {
	if override := strings.TrimSpace(os.Getenv("TRUSTAGE_CALLBACK_ENDPOINT")); override != "" {
		return strings.TrimRight(override, "/")
	}
	if audience := strings.TrimSpace(os.Getenv("OAUTH2_RESOURCE_AUDIENCE")); strings.HasPrefix(audience, "http://") ||
		strings.HasPrefix(audience, "https://") {
		return strings.TrimRight(audience, "/")
	}
	namespace := "platform"
	if raw, readErr := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace"); readErr == nil &&
		strings.TrimSpace(string(raw)) != "" {
		namespace = strings.TrimSpace(string(raw))
	}
	return "http://" + serviceName + "." + namespace + ".svc:80"
}

func documents(endpoint string, retentionEvery, catchupEvery time.Duration) (fs.FS, error) {
	retentionCron, err := intervalToCron(retentionEvery, defaultRetentionEvery)
	if err != nil {
		return nil, fmt.Errorf("retention schedule: %w", err)
	}
	catchupCron, err := intervalToCron(catchupEvery, defaultCatchupEvery)
	if err != nil {
		return nil, fmt.Errorf("catch-up schedule: %w", err)
	}
	sub, err := fs.Sub(workflowFiles, "workflows")
	if err != nil {
		return nil, fmt.Errorf("embedded workflows: %w", err)
	}
	out := fstest.MapFS{}
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		raw, readErr := fs.ReadFile(sub, path)
		if readErr != nil {
			return readErr
		}
		text := strings.ReplaceAll(string(raw), endpointPlaceholder, strings.TrimRight(endpoint, "/"))
		text = strings.ReplaceAll(text, retentionPlaceholder, retentionCron)
		text = strings.ReplaceAll(text, catchupPlaceholder, catchupCron)
		if strings.Contains(text, "${") {
			return fmt.Errorf("%s: unresolved placeholder", path)
		}
		out[path] = &fstest.MapFile{Data: []byte(text)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// intervalToCron converts a duration Trustage can express as a UTC cron.
// Zero uses fallback. Only whole minutes that divide an hour, or whole hours
// that divide a day, are accepted.
func intervalToCron(every, fallback time.Duration) (string, error) {
	if every <= 0 {
		every = fallback
	}
	if every%time.Minute != 0 {
		return "", fmt.Errorf("%s is not a whole number of minutes", every)
	}
	const (
		minutesPerHour = 60
		hoursPerDay    = 24
	)
	minutes := int(every / time.Minute)
	if minutes < minutesPerHour {
		if minutesPerHour%minutes != 0 {
			return "", fmt.Errorf("%s does not divide an hour", every)
		}
		if minutes == 1 {
			return "* * * * *", nil
		}
		return fmt.Sprintf("*/%d * * * *", minutes), nil
	}
	if minutes%minutesPerHour != 0 {
		return "", fmt.Errorf("%s is not a whole number of hours", every)
	}
	hours := minutes / minutesPerHour
	switch {
	case hours == hoursPerDay:
		return "0 0 * * *", nil
	case hours < hoursPerDay && hoursPerDay%hours == 0:
		return fmt.Sprintf("0 */%d * * *", hours), nil
	default:
		return "", fmt.Errorf("%s does not divide a day", every)
	}
}
