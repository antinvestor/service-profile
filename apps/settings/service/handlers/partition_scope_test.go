package handlers_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	commonv1 "buf.build/gen/go/antinvestor/common/protocolbuffers/go/common/v1"
	"buf.build/gen/go/antinvestor/settingz/connectrpc/go/v2/settings/v1/settingsv1connect"
	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

const firstValue, secondValue = "first partition", "second partition"

// partitionTransport authenticates a service account and, when partition is
// set, names the partition the request is for, as the platform's clients do.
type partitionTransport struct {
	bearerTransport

	tenantID, partitionID string
}

func (p partitionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if p.partitionID != "" {
		req.Header.Set("X-Tenant-Id", p.tenantID)
		req.Header.Set("X-Partition-Id", p.partitionID)
	}
	return p.bearerTransport.RoundTrip(req)
}

// partition is another partition of the same running service.
func (p *partitionAPI) partition(tenantID string) *partitionAPI {
	other := *p
	other.tenantID, other.partitionID = tenantID, util.IDString()
	return &other
}

// serviceAccount returns a client for a platform service account at home in
// p, for requests naming target (p itself when nil). The account holds every
// settings permission on p and on each partition in on, and ext is added to
// its token.
func (p *partitionAPI) serviceAccount(
	ctx context.Context, target *partitionAPI, ext map[string]any, on ...*partitionAPI,
) settingsv1connect.SettingsServiceClient {
	id := util.IDString()
	auth := p.svc.SecurityManager().GetAuthorizer(ctx)
	for _, at := range append([]*partitionAPI{p}, on...) {
		path := at.tenantID + "/" + at.partitionID
		p.suite.Require().NoError(auth.WriteTuple(ctx, authz.BuildServiceAccessTuple(path, id)))
		for _, permission := range []string{
			authz.PermissionSettingView, authz.PermissionSettingManage,
			authz.PermissionSettingSecretManage, authz.PermissionSettingSecretRead,
		} {
			p.suite.SeedServiceAccountPermission(ctx, p.svc, at.tenantID, at.partitionID, id, permission)
		}
	}

	claims := &security.AuthenticationClaims{
		TenantID: p.tenantID, PartitionID: p.partitionID, ProfileID: id,
		Ext: map[string]any{"service_account_id": "sa-" + id, "roles": []string{"internal"}},
	}
	for k, v := range ext {
		claims.Ext[k] = v
	}
	claims.Subject = id
	token := util.RandomAlphaNumericString(24)
	p.auth.mu.Lock()
	p.auth.claims[token] = claims
	p.auth.mu.Unlock()

	transport := partitionTransport{bearerTransport: bearerTransport{token: token}}
	if target != nil {
		transport.tenantID, transport.partitionID = target.tenantID, target.partitionID
	}
	return settingsv1connect.NewSettingsServiceClient(connect.NewClient(
		connecthttp.NewTransport(&http.Client{Transport: transport}, p.url)))
}

// refs returns the partition's stored setting references.
func (p *partitionAPI) refs(ctx context.Context) []models.SettingRef {
	var refs []models.SettingRef
	db := p.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName).
		DB(tenancy.WithSkipEnforcement(ctx), true)
	p.suite.Require().NoError(db.
		Where("tenant_id = ? AND partition_id = ?", p.tenantID, p.partitionID).Find(&refs).Error)
	return refs
}

func scopeKey() *settingsv1.Setting {
	return &settingsv1.Setting{Module: "scope", Name: "connection", Object: "scope", ObjectId: "default"}
}

func listValues(
	ctx context.Context, t *testing.T, client settingsv1connect.SettingsServiceClient,
) []string {
	t.Helper()
	stream, err := client.List(ctx, &settingsv1.ListRequest{Key: &settingsv1.Setting{Module: "scope"}})
	require.NoError(t, err)
	var values []string
	for {
		page, receiveErr := stream.Receive()
		if errors.Is(receiveErr, io.EOF) {
			return values
		}
		require.NoError(t, receiveErr)
		for _, object := range page.GetData() {
			values = append(values, object.GetValue()+object.GetFingerprint())
		}
	}
}

// partitionPair is two partitions and a platform service account's clients
// for each.
type partitionPair struct {
	home, first, second     *partitionAPI
	asFirst, asSecond, bare settingsv1connect.SettingsServiceClient
}

// eachPair runs test for two partitions of different tenants, two of the same
// tenant, and an account whose own token lists the other partition as well.
func (s *ProtectedSettingsSuite) eachPair(test func(t *testing.T, p partitionPair)) {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		for _, tc := range []struct {
			name                  string
			sameTenant, listFirst bool
		}{
			{name: "different tenants"},
			{name: "same tenant", sameTenant: true},
			{name: "token lists the other partition", sameTenant: true, listFirst: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := t.Context()
				home := s.api(t, dep)
				first := home.partition(util.IDString())
				second := home.partition(util.IDString())
				if tc.sameTenant {
					second.tenantID = first.tenantID
				}
				var ext map[string]any
				if tc.listFirst {
					ext = map[string]any{"partition_ids": []string{first.partitionID}}
				}
				test(t, partitionPair{
					home: home, first: first, second: second,
					asFirst:  home.serviceAccount(ctx, first, nil, first),
					asSecond: home.serviceAccount(ctx, second, ext, second),
					bare:     home.serviceAccount(ctx, nil, nil, first, second),
				})
			})
		}
	})
}

// set stores value under scopeKey as a freshly signed-in owner of p.
func (p *partitionAPI) set(ctx context.Context, value string, secret bool) {
	owner := p.person(ctx, authz.RoleOwner, time.Second)
	_, err := owner.Set(ctx, &settingsv1.SetRequest{Key: scopeKey(), Value: value, Secret: secret})
	p.suite.Require().NoError(err)
}

// requireAbsent checks that no RPC of client reaches the setting.
func requireAbsent(t *testing.T, client settingsv1connect.SettingsServiceClient) {
	t.Helper()
	t.Run("get", func(t *testing.T) {
		got, err := client.Get(t.Context(), &settingsv1.GetRequest{Key: scopeKey()})
		require.NoError(t, err)
		require.Empty(t, got.GetData().GetId())
		require.Empty(t, got.GetData().GetValue())
		require.Empty(t, got.GetData().GetFingerprint())
	})
	t.Run("list", func(t *testing.T) {
		require.Empty(t, listValues(t.Context(), t, client))
	})
	t.Run("resolve secret", func(t *testing.T) {
		_, err := client.ResolveSecret(t.Context(), &settingsv1.ResolveSecretRequest{Key: scopeKey()})
		requireError(t, err, connect.CodeNotFound, "")
	})
	t.Run("delete", func(t *testing.T) {
		_, err := client.Delete(t.Context(), &settingsv1.DeleteRequest{Key: scopeKey()})
		requireError(t, err, connect.CodeNotFound, "")
	})
}

// TestPartitionScope_Reads: a service account reads the settings of the
// partition its request names, its own partition when it names none, and
// nothing when that partition has no such setting.
func (s *ProtectedSettingsSuite) TestPartitionScope_Reads() {
	s.eachPair(func(t *testing.T, p partitionPair) {
		ctx := t.Context()
		p.first.set(ctx, firstValue, false)
		requireAbsent(t, p.asSecond)
		requireAbsent(t, p.bare)

		p.second.set(ctx, secondValue, false)
		for client, want := range map[settingsv1connect.SettingsServiceClient]string{
			p.asFirst: firstValue, p.asSecond: secondValue,
		} {
			got, err := client.Get(ctx, &settingsv1.GetRequest{Key: scopeKey()})
			require.NoError(t, err)
			require.Equal(t, want, got.GetData().GetValue())
			require.Equal(t, []string{want}, listValues(ctx, t, client))
			resolved, err := client.ResolveSecret(ctx, &settingsv1.ResolveSecretRequest{Key: scopeKey()})
			require.NoError(t, err)
			require.Equal(t, want, resolved.GetData().GetValue())
		}
		requireAbsent(t, p.bare)

		// Search is not implemented, so it returns no setting of any partition.
		stream, err := p.asSecond.Search(ctx, &commonv1.SearchRequest{Query: "connection"})
		if err == nil {
			_, err = stream.Receive()
		}
		requireError(t, err, connect.CodeUnimplemented, "")
	})
}

// TestPartitionScope_Secrets: the same for secret settings.
func (s *ProtectedSettingsSuite) TestPartitionScope_Secrets() {
	s.eachPair(func(t *testing.T, p partitionPair) {
		ctx := t.Context()
		p.first.set(ctx, firstValue, true)
		requireAbsent(t, p.asSecond)

		p.second.set(ctx, secondValue, true)
		for client, want := range map[settingsv1connect.SettingsServiceClient]string{
			p.asFirst: firstValue, p.asSecond: secondValue,
		} {
			resolved, err := client.ResolveSecret(ctx, &settingsv1.ResolveSecretRequest{Key: scopeKey()})
			require.NoError(t, err)
			require.Equal(t, want, resolved.GetData().GetValue())
			require.Len(t, listValues(ctx, t, client), 1)
		}
	})
}

// TestPartitionScope_Writes: a service account's Set and Delete touch only
// the partition the request names.
func (s *ProtectedSettingsSuite) TestPartitionScope_Writes() {
	s.eachPair(func(t *testing.T, p partitionPair) {
		ctx := t.Context()
		p.first.set(ctx, firstValue, false)

		for _, value := range []string{"created", secondValue} {
			_, err := p.asSecond.Set(ctx, &settingsv1.SetRequest{Key: scopeKey(), Value: value})
			require.NoError(t, err)
		}
		require.Len(t, p.first.refs(ctx), 1)
		require.Len(t, p.second.refs(ctx), 1, "the setting is stored in the partition the request names")
		require.Empty(t, p.home.refs(ctx))

		got, err := p.asFirst.Get(ctx, &settingsv1.GetRequest{Key: scopeKey()})
		require.NoError(t, err)
		require.Equal(t, firstValue, got.GetData().GetValue())

		_, err = p.asSecond.Delete(ctx, &settingsv1.DeleteRequest{Key: scopeKey()})
		require.NoError(t, err)
		require.Len(t, p.first.refs(ctx), 1)
		require.Empty(t, p.second.refs(ctx))
		requireAbsent(t, p.asSecond)
	})
}

// TestPartitionScope_RequiresTenancy: a token without a tenant or partition
// is refused, not treated as naming all of them.
func (s *ProtectedSettingsSuite) TestPartitionScope_RequiresTenancy() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		p.set(t.Context(), firstValue, false)
		for name, tenancyOf := range map[string]partitionAPI{
			"no partition": {tenantID: p.tenantID},
			"no tenant":    {partitionID: p.partitionID},
			"neither":      {},
		} {
			t.Run(name, func(t *testing.T) {
				caller := *p
				caller.tenantID, caller.partitionID = tenancyOf.tenantID, tenancyOf.partitionID
				client := caller.client(util.IDString(), map[string]any{"roles": []string{"internal"}})
				_, err := client.Get(t.Context(), &settingsv1.GetRequest{Key: scopeKey()})
				requireError(t, err, connect.CodePermissionDenied, "")
			})
		}
	})
}
