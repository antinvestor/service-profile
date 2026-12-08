package trustage_test

import (
	"context"
	"sync"
	"testing"
	"time"

	workflowv1 "github.com/antinvestor/service-trustage/gen/go/workflow/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/antinvestor/service-profile/apps/geolocation/service/trustage"
)

type recordingWorkflows struct {
	mu        sync.Mutex
	creates   int
	activates int
	seen      map[string]struct{}
	crons     map[string]string
	endpoint  string
}

func (r *recordingWorkflows) ListWorkflows(
	context.Context, *workflowv1.ListWorkflowsRequest,
) (*workflowv1.ListWorkflowsResponse, error) {
	return &workflowv1.ListWorkflowsResponse{}, nil
}

func (r *recordingWorkflows) CreateWorkflow(
	_ context.Context, req *workflowv1.CreateWorkflowRequest,
) (*workflowv1.CreateWorkflowResponse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.creates++
	name := req.GetDsl().GetFields()["name"].GetStringValue()
	raw, err := protojson.Marshal(req.GetDsl())
	if err != nil {
		return nil, err
	}
	text := string(raw)
	if r.endpoint == "" {
		r.endpoint = text
	}
	schedules := req.GetDsl().GetFields()["schedules"].GetListValue().GetValues()
	if len(schedules) == 1 {
		if r.crons == nil {
			r.crons = map[string]string{}
		}
		r.crons[name] = schedules[0].GetStructValue().GetFields()["cron_expr"].GetStringValue()
	}
	if _, ok := r.seen[name]; ok {
		return &workflowv1.CreateWorkflowResponse{Workflow: &workflowv1.WorkflowDefinition{
			Id: name, Status: workflowv1.WorkflowStatus_WORKFLOW_STATUS_ACTIVE,
		}}, nil
	}
	if r.seen == nil {
		r.seen = map[string]struct{}{}
	}
	r.seen[name] = struct{}{}
	return &workflowv1.CreateWorkflowResponse{Workflow: &workflowv1.WorkflowDefinition{
		Id: name, Status: workflowv1.WorkflowStatus_WORKFLOW_STATUS_DRAFT,
	}}, nil
}

func (r *recordingWorkflows) ActivateWorkflow(
	context.Context, *workflowv1.ActivateWorkflowRequest,
) (*workflowv1.ActivateWorkflowResponse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activates++
	return &workflowv1.ActivateWorkflowResponse{}, nil
}

func TestSyncWorkflowsIsIdempotent(t *testing.T) {
	t.Parallel()

	client := &recordingWorkflows{}
	ctx := t.Context()
	err := trustage.SyncWithClient(ctx, client, "https://geo.example/", 24*time.Hour, 5*time.Minute)
	require.NoError(t, err)
	err = trustage.SyncWithClient(ctx, client, "https://geo.example/", 24*time.Hour, 5*time.Minute)
	require.NoError(t, err)

	client.mu.Lock()
	defer client.mu.Unlock()
	require.Equal(t, 4, client.creates)
	require.Equal(t, 2, client.activates)
	require.Equal(t, "0 0 * * *", client.crons["geolocation_retention"])
	require.Equal(t, "*/5 * * * *", client.crons["geolocation_catchup"])
	require.Contains(t, client.endpoint, "https://geo.example")
	require.NotContains(t, client.endpoint, "${")
}

func TestSyncRejectsAnIntervalTrustageCannotSchedule(t *testing.T) {
	t.Parallel()

	err := trustage.SyncWithClient(
		t.Context(),
		&recordingWorkflows{},
		"https://geo.example",
		90*time.Minute,
		5*time.Minute,
	)
	require.Error(t, err)
}

func TestSyncSkipsWhenTrustageIsNotConfigured(t *testing.T) {
	t.Setenv("TRUSTAGE_URL", "")
	t.Setenv("TRUSTAGE_SERVICE_URI", "")
	require.NoError(t, trustage.Sync(t.Context(), nil, time.Hour, 5*time.Minute, false))
}
