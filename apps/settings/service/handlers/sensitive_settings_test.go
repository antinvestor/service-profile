package handlers_test

import (
	"context"
	"io"
	"testing"
	"time"

	"buf.build/gen/go/antinvestor/settingz/connectrpc/go/v2/settings/v1/settingsv1connect"
	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/models"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
)

const credential = `{"key":"do_not_leak"}`

// sensitiveKeys are credentials as their writers and readers address them.
func sensitiveKeys() map[string]*settingsv1.Setting {
	keys := map[string]*settingsv1.Setting{
		"whatsapp connection": {
			Name: "route-1", Object: "WhatsApp", ObjectId: "notification.whatsapp", Module: "WhatsApp",
		},
		"paysafe connection": {
			Name: "tenant:t1", Object: "Paysafe", ObjectId: "Default", Module: "Paysafe",
		},
		"paysafe connection of a partition": {
			Name: "tenant:t1/partition:p1", Object: "Paysafe", ObjectId: "Default", Module: "Paysafe",
		},
		"dodo connection": {
			Name: "tenant:t1/partition:p1", Object: "dodo", ObjectId: "dodo", Module: "dodo",
		},
		"without object": {
			Name: "tenant:t2", Module: "Paysafe",
		},
		"another object id": {
			Name: "tenant:t3", Object: "Paysafe", ObjectId: "other", Module: "Paysafe",
		},
		"another language": {
			Name: "tenant:t4", Object: "Paysafe", ObjectId: "Default", Module: "Paysafe", Lang: "fr",
		},
		"another letter case": {
			Name: "tenant:t5", Object: "paysafe", ObjectId: "default", Module: "PAYSAFE",
		},
	}
	for _, object := range []string{
		"smtp_password", "whatsapp_app_secret", "whatsapp_verify_token", "whatsapp_access_token",
	} {
		keys["channel "+object] = &settingsv1.Setting{
			Name: "notification", Object: object, ObjectId: "default", Module: "notification",
		}
	}
	return keys
}

// storePlain writes a row as it was stored before its key became sensitive.
func (p *partitionAPI) storePlain(ctx context.Context, t *testing.T, key *settingsv1.Setting, value string) {
	t.Helper()
	ctx = p.suite.WithAuthClaims(ctx, p.tenantID, p.partitionID, util.IDString())
	pool := p.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	ref := &models.SettingRef{
		Name: key.GetName(), Object: key.GetObject(), ObjectID: key.GetObjectId(),
		Language: key.GetLang(), Module: key.GetModule(),
	}
	require.NoError(t, repository.NewReferenceRepository(ctx, pool, p.svc.WorkManager()).Create(ctx, ref))
	require.NoError(t, repository.NewSettingValRepository(ctx, pool, p.svc.WorkManager()).
		Create(ctx, &models.SettingVal{Ref: ref.GetID(), Detail: value}))
}

func (p *partitionAPI) secretReader(ctx context.Context) settingsv1connect.SettingsServiceClient {
	id := util.IDString()
	p.suite.SeedTenantAccess(ctx, p.svc, p.tenantID, p.partitionID, id)
	p.suite.SeedServiceAccountPermission(
		ctx, p.svc, p.tenantID, p.partitionID, id, authz.PermissionSettingSecretRead)
	return p.client(id, map[string]any{"service_account_id": "sa-reader"})
}

func list(
	ctx context.Context, t *testing.T, cli settingsv1connect.SettingsServiceClient, key *settingsv1.Setting,
) []*settingsv1.SettingObject {
	t.Helper()
	stream, err := cli.List(ctx, &settingsv1.ListRequest{Key: &settingsv1.Setting{Module: key.GetModule()}})
	require.NoError(t, err)
	var out []*settingsv1.SettingObject
	for {
		msg, recvErr := stream.Receive()
		if recvErr != nil {
			require.ErrorIs(t, recvErr, io.EOF)
			return out
		}
		out = append(out, msg.GetData()...)
	}
}

// TestSensitive_AlwaysStoredAsSecret: a credential key is a secret whatever
// the client sends, from its first write on.
func (s *ProtectedSettingsSuite) TestSensitive_AlwaysStoredAsSecret() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		ctx := t.Context()
		admin := p.person(ctx, authz.RoleAdmin, time.Second)
		staleAdmin := p.person(ctx, authz.RoleAdmin, 10*time.Minute)
		member := p.person(ctx, authz.RoleMember, time.Second)
		reader := p.secretReader(ctx)

		for name, key := range sensitiveKeys() {
			t.Run(name, func(t *testing.T) {
				plain := &settingsv1.SetRequest{Key: key, Value: credential, Secret: false}
				_, err := member.Set(t.Context(), plain)
				requireError(t, err, connect.CodePermissionDenied, "")
				_, err = staleAdmin.Set(t.Context(), plain)
				requireError(t, err, connect.CodeUnauthenticated, freshLoginRequired)

				set, err := admin.Set(t.Context(), plain)
				require.NoError(t, err)
				require.True(t, set.GetData().GetSecret())
				require.Empty(t, set.GetData().GetValue())
				require.NotEmpty(t, set.GetData().GetFingerprint())

				_, err = member.Get(t.Context(), &settingsv1.GetRequest{Key: key})
				requireError(t, err, connect.CodePermissionDenied, "")
				resolved, err := reader.ResolveSecret(t.Context(), &settingsv1.ResolveSecretRequest{Key: key})
				require.NoError(t, err)
				require.JSONEq(t, credential, resolved.GetData().GetValue())
			})
		}
	})
}

// TestSensitive_PlainRowsReadAsSecrets: a credential still stored in plain
// text is treated as the secret it is, until it is sealed.
func (s *ProtectedSettingsSuite) TestSensitive_PlainRowsReadAsSecrets() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		ctx := t.Context()
		admin := p.person(ctx, authz.RoleAdmin, time.Second)
		staleAdmin := p.person(ctx, authz.RoleAdmin, 10*time.Minute)
		member := p.person(ctx, authz.RoleMember, time.Second)
		reader := p.secretReader(ctx)

		for name, key := range sensitiveKeys() {
			t.Run(name, func(t *testing.T) {
				p.storePlain(t.Context(), t, key, credential)

				_, err := member.Get(t.Context(), &settingsv1.GetRequest{Key: key})
				requireError(t, err, connect.CodePermissionDenied, "")
				require.Empty(t, list(t.Context(), t, member, key), "members do not see it listed")
				_, err = member.Delete(t.Context(), &settingsv1.DeleteRequest{Key: key})
				requireError(t, err, connect.CodePermissionDenied, "")
				_, err = staleAdmin.Delete(t.Context(), &settingsv1.DeleteRequest{Key: key})
				requireError(t, err, connect.CodeUnauthenticated, freshLoginRequired)

				got, err := admin.Get(t.Context(), &settingsv1.GetRequest{Key: key})
				require.NoError(t, err)
				require.True(t, got.GetData().GetSecret())
				require.Empty(t, got.GetData().GetValue())
				listed := list(t.Context(), t, admin, key)
				require.NotEmpty(t, listed)
				for _, object := range listed {
					require.True(t, object.GetSecret())
					require.Empty(t, object.GetValue())
				}

				resolved, err := reader.ResolveSecret(t.Context(), &settingsv1.ResolveSecretRequest{Key: key})
				require.NoError(t, err, "the integration keeps reading it")
				require.JSONEq(t, credential, resolved.GetData().GetValue())

				deleted, err := admin.Delete(t.Context(), &settingsv1.DeleteRequest{Key: key})
				require.NoError(t, err)
				require.Empty(t, deleted.GetData().GetValue(), "a delete does not echo the credential")
			})
		}
	})
}

// TestSensitive_MemberCannotSupplyACredential: an integration is only ever
// handed a credential an owner or admin stored. A member can neither fill a
// key that is not set yet nor add a row beside the one that is, under another
// language.
func (s *ProtectedSettingsSuite) TestSensitive_MemberCannotSupplyACredential() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		ctx := t.Context()
		admin := p.person(ctx, authz.RoleAdmin, time.Second)
		member := p.person(ctx, authz.RoleMember, time.Second)
		reader := p.secretReader(ctx)
		key := &settingsv1.Setting{Name: "tenant:t1", Object: "Paysafe", ObjectId: "Default", Module: "Paysafe"}
		otherLanguage := &settingsv1.Setting{
			Name: "tenant:t1", Object: "Paysafe", ObjectId: "Default", Module: "Paysafe", Lang: "fr",
		}

		t.Run("a key that is not set yet", func(t *testing.T) {
			_, err := member.Set(t.Context(), &settingsv1.SetRequest{Key: key, Value: "from a member"})
			requireError(t, err, connect.CodePermissionDenied, "")
			_, err = reader.ResolveSecret(t.Context(), &settingsv1.ResolveSecretRequest{Key: key})
			requireError(t, err, connect.CodeNotFound, "")
		})

		t.Run("a second row under another language", func(t *testing.T) {
			_, err := admin.Set(t.Context(), &settingsv1.SetRequest{Key: key, Value: credential})
			require.NoError(t, err)
			_, err = member.Set(t.Context(), &settingsv1.SetRequest{Key: otherLanguage, Value: "from a member"})
			requireError(t, err, connect.CodePermissionDenied, "")

			_, err = reader.ResolveSecret(t.Context(), &settingsv1.ResolveSecretRequest{Key: otherLanguage})
			requireError(t, err, connect.CodeNotFound, "")
			resolved, err := reader.ResolveSecret(t.Context(), &settingsv1.ResolveSecretRequest{Key: key})
			require.NoError(t, err)
			require.JSONEq(t, credential, resolved.GetData().GetValue())
			require.Len(t, list(t.Context(), t, admin, key), 1, "no second row")
		})
	})
}

// The channel settings that are not credentials stay ordinary.
func (s *ProtectedSettingsSuite) TestSensitive_OtherChannelSettingsStayPlain() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		member := p.person(t.Context(), authz.RoleMember, time.Hour)
		key := &settingsv1.Setting{
			Name: "notification", Object: "smtp_host", ObjectId: "default", Module: "notification"}
		_, err := member.Set(t.Context(), &settingsv1.SetRequest{Key: key, Value: "mail.example.test"})
		require.NoError(t, err)
		got, err := member.Get(t.Context(), &settingsv1.GetRequest{Key: key})
		require.NoError(t, err)
		require.Equal(t, "mail.example.test", got.GetData().GetValue())
	})
}
