package handlers

import (
	"context"

	commonv1 "buf.build/gen/go/antinvestor/common/protocolbuffers/go/common/v1"
	"buf.build/gen/go/antinvestor/settingz/connectrpc/go/v2/settings/v1/settingsv1connect"
	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"

	"github.com/antinvestor/service-profile/apps/settings/service/business"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
	"github.com/antinvestor/service-profile/pkg/errorutil"
)

type SettingsServer struct {
	settingBusiness business.SettingsBusiness
	settingsv1connect.UnimplementedSettingsServiceHandler
}

func NewSettingsServer(
	ctx context.Context,
	svc *frame.Service,
	ring *secrets.KeyRing,
	checker business.PermissionChecker,
) *SettingsServer {
	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)

	refRepo := repository.NewReferenceRepository(ctx, dbPool, workMan)
	valRepo := repository.NewSettingValRepository(ctx, dbPool, workMan)
	auditRepo := repository.NewSettingAuditRepository(ctx, dbPool, workMan)
	box := secrets.NewBox(ring, repository.NewTenantKeyRepository(ctx, dbPool, workMan))

	return &SettingsServer{
		settingBusiness: business.NewSettingsBusiness(refRepo, valRepo, auditRepo, box, checker),
	}
}

// Get a single setting and its stored value.
func (s *SettingsServer) Get(
	ctx context.Context,
	req *settingsv1.GetRequest,
) (*settingsv1.GetResponse, error) {
	resp, err := s.settingBusiness.Get(ctx, req)
	if err != nil {
		return nil, errorutil.CleanErr(err)
	}
	return resp, nil
}

// Set save the setting value appropriately.
func (s *SettingsServer) Set(
	ctx context.Context,
	req *settingsv1.SetRequest,
) (*settingsv1.SetResponse, error) {
	resp, err := s.settingBusiness.Set(ctx, req)
	if err != nil {
		return nil, errorutil.CleanErr(err)
	}
	return resp, nil
}

// Delete removes a setting and its value.
func (s *SettingsServer) Delete(
	ctx context.Context,
	req *settingsv1.DeleteRequest,
) (*settingsv1.DeleteResponse, error) {
	resp, err := s.settingBusiness.Delete(ctx, req)
	if err != nil {
		return nil, errorutil.CleanErr(err)
	}
	return resp, nil
}

// ResolveSecret returns a setting's plaintext value to a service account
// holding setting_secret_read.
func (s *SettingsServer) ResolveSecret(
	ctx context.Context,
	req *settingsv1.ResolveSecretRequest,
) (*settingsv1.ResolveSecretResponse, error) {
	resp, err := s.settingBusiness.ResolveSecret(ctx, req)
	if err != nil {
		return nil, errorutil.CleanErr(err)
	}
	return resp, nil
}

// List Pulls all setting values that match some criteria in the name & any other setting properties.
func (s *SettingsServer) List(
	ctx context.Context,
	req *settingsv1.ListRequest,
	stream settingsv1connect.SettingsServiceListServerStream,
) error {
	response, err := s.settingBusiness.List(ctx, req)

	if err != nil {
		return errorutil.CleanErr(err)
	}
	return stream.Send(&settingsv1.ListResponse{Data: response})
}

// Search Streams setting values that match some criteria in the name & any other setting properties.
func (s *SettingsServer) Search(
	ctx context.Context,
	req *commonv1.SearchRequest,
	stream settingsv1connect.SettingsServiceSearchServerStream,
) error {
	resp, err := s.settingBusiness.Search(ctx, req)

	if err != nil {
		return errorutil.CleanErr(err)
	}

	for {
		result, ok := resp.ReadResult(ctx)

		if !ok {
			return nil
		}

		if result.IsError() {
			return errorutil.CleanErr(result.Error())
		}

		sErr := stream.Send(&settingsv1.SearchResponse{Data: result.Item()})
		if sErr != nil {
			return errorutil.CleanErr(sErr)
		}
	}
}
