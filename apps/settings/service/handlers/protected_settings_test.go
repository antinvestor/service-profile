package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"buf.build/gen/go/antinvestor/settingz/connectrpc/go/v2/settings/v1/settingsv1connect"
	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/antinvestor/common/freshlogin"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/handlers"
	"github.com/antinvestor/service-profile/apps/settings/tests"
)

const (
	freshLoginRequired = "fresh login required (max_age=300)"
	enabledMethods     = `{"methods":["card"]}`
	otherMethods       = `{"methods":["mobile_money"]}`
)

// tokenAuthenticator stands in for JWT verification: a bearer token names the
// claims it carries. Everything after it is the real chain.
type tokenAuthenticator struct {
	mu     sync.Mutex
	claims map[string]*security.AuthenticationClaims
}

func (a *tokenAuthenticator) Authenticate(
	ctx context.Context, token string, _ ...security.AuthOption,
) (context.Context, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	claims, ok := a.claims[token]
	if !ok {
		return ctx, errors.New("unknown token")
	}
	return security.VerifiedTokenClaimsToContext(claims.ClaimsToContext(ctx), claims), nil
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(req)
}

// ProtectedSettingsSuite calls the settings API over HTTP, through its real
// interceptor chain, against real Postgres (with RLS) and Keto.
type ProtectedSettingsSuite struct {
	tests.SettingsBaseTestSuite
}

func TestProtectedSettings(t *testing.T) {
	suite.Run(t, new(ProtectedSettingsSuite))
}

// partitionAPI is one partition of a running settings service.
type partitionAPI struct {
	suite                 *ProtectedSettingsSuite
	svc                   *frame.Service
	auth                  *tokenAuthenticator
	url                   string
	tenantID, partitionID string
}

func (s *ProtectedSettingsSuite) api(t *testing.T, dep *definition.DependencyOption) *partitionAPI {
	ctx, svc := s.CreateService(t, dep)
	auth := &tokenAuthenticator{claims: map[string]*security.AuthenticationClaims{}}
	handler, err := handlers.NewHTTPHandler(ctx, svc, auth, s.FreshKeyRing())
	require.NoError(t, err)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &partitionAPI{
		suite: s, svc: svc, auth: auth, url: server.URL,
		tenantID: util.IDString(), partitionID: util.IDString(),
	}
}

// person signs a new holder of role in; loginAge is how long ago they
// authenticated.
func (p *partitionAPI) person(
	ctx context.Context, role string, loginAge time.Duration,
) settingsv1connect.SettingsServiceClient {
	profileID := util.IDString()
	p.suite.SeedTenantAccess(ctx, p.svc, p.tenantID, p.partitionID, profileID)
	p.suite.SeedTenantRole(ctx, p.svc, p.tenantID, p.partitionID, profileID, role)
	return p.client(profileID, map[string]any{
		freshlogin.ClaimAuthTime: float64(time.Now().Add(-loginAge).Unix()),
	})
}

func (p *partitionAPI) client(profileID string, ext map[string]any) settingsv1connect.SettingsServiceClient {
	claims := &security.AuthenticationClaims{
		TenantID: p.tenantID, PartitionID: p.partitionID, ProfileID: profileID,
		AccessID: util.IDString(), SessionID: util.IDString(), DeviceID: "test-device", Ext: ext,
	}
	claims.Subject = profileID
	token := util.RandomAlphaNumericString(24)
	p.auth.mu.Lock()
	p.auth.claims[token] = claims
	p.auth.mu.Unlock()
	return settingsv1connect.NewSettingsServiceClient(connect.NewClient(
		connecthttp.NewTransport(&http.Client{Transport: bearerTransport{token: token}}, p.url)))
}

// paymentMethodsKey is the key checkout reads a partition's methods by
// (service-payment apps/checkout partition_methods.go).
func paymentMethodsKey() *settingsv1.Setting {
	return &settingsv1.Setting{
		Name: "checkout", Object: "payment_methods", ObjectId: "default", Module: "payment_methods",
	}
}

func requireError(t *testing.T, err error, code connect.Code, message string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, connect.CodeOf(err), "unexpected error: %v", err)
	if message != "" {
		var cerr *connect.Error
		require.ErrorAs(t, err, &cerr)
		require.Equal(t, message, cerr.Message())
	}
}

// keyVariants are requests that name the payment methods setting, or reach
// its row, in another way than checkout's own key.
func keyVariants() map[string]*settingsv1.Setting {
	variant := func(change func(*settingsv1.Setting)) *settingsv1.Setting {
		key := paymentMethodsKey()
		change(key)
		return key
	}
	return map[string]*settingsv1.Setting{
		"checkout's key":  paymentMethodsKey(),
		"empty object id": variant(func(k *settingsv1.Setting) { k.ObjectId = "" }),
		"empty object":    variant(func(k *settingsv1.Setting) { k.Object = "" }),
		"object id and language empty": variant(func(k *settingsv1.Setting) {
			k.ObjectId, k.Lang = "", ""
		}),
		"object and object id empty": variant(func(k *settingsv1.Setting) { k.Object, k.ObjectId = "", "" }),
		"another object, no object id": variant(func(k *settingsv1.Setting) {
			k.Object, k.ObjectId = "something_else", ""
		}),
		"another language":  variant(func(k *settingsv1.Setting) { k.Lang = "fr" }),
		"another object id": variant(func(k *settingsv1.Setting) { k.ObjectId = "another" }),
		"mismatched module": variant(func(k *settingsv1.Setting) { k.Module = "some_module" }),
		"empty module":      variant(func(k *settingsv1.Setting) { k.Module = "" }),
		"another name":      variant(func(k *settingsv1.Setting) { k.Name = "another" }),
		"upper case": variant(func(k *settingsv1.Setting) {
			k.Name, k.Object, k.Module = "CHECKOUT", "Payment_Methods", "PAYMENT_METHODS"
		}),
		"surrounding whitespace": variant(func(k *settingsv1.Setting) {
			k.Name, k.Object, k.Module = " checkout", "payment_methods\t", " payment_methods\n"
		}),
	}
}

// TestSet: changing payment methods takes setting_secret_manage (owner,
// admin) and a login from the last five minutes, however the setting is
// addressed and whether or not it exists yet.
func (s *ProtectedSettingsSuite) TestSet() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		for _, stored := range []bool{false, true} {
			name := map[bool]string{false: "not set yet", true: "already set"}[stored]
			t.Run(name, func(t *testing.T) {
				p := s.api(t, dep)
				ctx := t.Context()
				owner := p.person(ctx, authz.RoleOwner, time.Second)
				member := p.person(ctx, authz.RoleMember, time.Second)
				staleMember := p.person(ctx, authz.RoleMember, time.Hour)
				staleAdmin := p.person(ctx, authz.RoleAdmin, 10*time.Minute)

				want := ""
				if stored {
					want = enabledMethods
					_, err := owner.Set(ctx, &settingsv1.SetRequest{Key: paymentMethodsKey(), Value: want})
					require.NoError(t, err)
				}
				for variant, key := range keyVariants() {
					t.Run(variant, func(t *testing.T) {
						req := &settingsv1.SetRequest{Key: key, Value: otherMethods}
						_, err := member.Set(t.Context(), req)
						requireError(t, err, connect.CodePermissionDenied, "")
						_, err = staleMember.Set(t.Context(), req)
						requireError(t, err, connect.CodePermissionDenied, "")
						_, err = staleAdmin.Set(t.Context(), req)
						requireError(t, err, connect.CodeUnauthenticated, freshLoginRequired)
					})
				}
				got, err := member.Get(ctx, &settingsv1.GetRequest{Key: paymentMethodsKey()})
				require.NoError(t, err, "reading stays open to members")
				require.Equal(t, want, got.GetData().GetValue(), "a refused write changes nothing")
			})
		}
	})
}

// TestSet_GatesTheRowItResolvesTo: Set's lookup lets a key with empty fields
// resolve to a fuller one, so a key that does not itself name a protected
// setting is still gated when the row it would write is one.
func (s *ProtectedSettingsSuite) TestSet_GatesTheRowItResolvesTo() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		ctx := t.Context()
		admin := p.person(ctx, authz.RoleAdmin, time.Second)
		member := p.person(ctx, authz.RoleMember, time.Second)
		staleAdmin := p.person(ctx, authz.RoleAdmin, 10*time.Minute)

		stored := paymentMethodsKey()
		stored.Module = "some_module"
		_, err := admin.Set(ctx, &settingsv1.SetRequest{Key: stored, Value: enabledMethods})
		require.NoError(t, err)

		req := &settingsv1.SetRequest{
			Key: &settingsv1.Setting{Name: "checkout", Module: "some_module"}, Value: otherMethods,
		}
		_, err = member.Set(ctx, req)
		requireError(t, err, connect.CodePermissionDenied, "")
		_, err = staleAdmin.Set(ctx, req)
		requireError(t, err, connect.CodeUnauthenticated, freshLoginRequired)
		got, err := member.Get(ctx, &settingsv1.GetRequest{Key: stored})
		require.NoError(t, err)
		require.JSONEq(t, enabledMethods, got.GetData().GetValue())
	})
}

// A freshly signed-in owner or admin changes the setting; a service account
// needs setting_secret_manage but no login.
func (s *ProtectedSettingsSuite) TestSet_Allowed() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		ctx := t.Context()
		botID, plainBotID := util.IDString(), util.IDString()
		for _, id := range []string{botID, plainBotID} {
			s.SeedTenantAccess(ctx, p.svc, p.tenantID, p.partitionID, id)
			s.SeedServiceAccountPermission(ctx, p.svc, p.tenantID, p.partitionID, id, authz.PermissionSettingManage)
		}
		s.SeedServiceAccountPermission(
			ctx, p.svc, p.tenantID, p.partitionID, botID, authz.PermissionSettingSecretManage)

		callers := map[string]settingsv1connect.SettingsServiceClient{
			"owner":           p.person(ctx, authz.RoleOwner, time.Second),
			"admin":           p.person(ctx, authz.RoleAdmin, time.Second),
			"service account": p.client(botID, map[string]any{"service_account_id": "sa-1"}),
		}
		for name, caller := range callers {
			t.Run(name, func(t *testing.T) {
				for _, value := range []string{enabledMethods, otherMethods} {
					got, err := caller.Set(t.Context(), &settingsv1.SetRequest{Key: paymentMethodsKey(), Value: value})
					require.NoError(t, err)
					require.Equal(t, value, got.GetData().GetValue(), "a protected setting is not a secret")
				}
			})
		}

		_, err := p.client(plainBotID, map[string]any{"service_account_id": "sa-2"}).
			Set(ctx, &settingsv1.SetRequest{Key: paymentMethodsKey(), Value: enabledMethods})
		requireError(t, err, connect.CodePermissionDenied, "")
	})
}

// TestDelete: removing the setting drops the partition to the deployment's
// fallback, so it takes the same permission and login as changing it.
func (s *ProtectedSettingsSuite) TestDelete() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		ctx := t.Context()
		admin := p.person(ctx, authz.RoleAdmin, time.Second)
		member := p.person(ctx, authz.RoleMember, time.Second)
		staleAdmin := p.person(ctx, authz.RoleAdmin, 10*time.Minute)

		withLang := paymentMethodsKey()
		withLang.Lang = "fr"
		for name, key := range map[string]*settingsv1.Setting{
			"checkout's key": paymentMethodsKey(), "another language": withLang,
		} {
			t.Run(name, func(t *testing.T) {
				_, err := admin.Set(t.Context(), &settingsv1.SetRequest{Key: key, Value: enabledMethods})
				require.NoError(t, err)

				req := &settingsv1.DeleteRequest{Key: key}
				_, err = member.Delete(t.Context(), req)
				requireError(t, err, connect.CodePermissionDenied, "")
				_, err = staleAdmin.Delete(t.Context(), req)
				requireError(t, err, connect.CodeUnauthenticated, freshLoginRequired)

				got, err := member.Get(t.Context(), &settingsv1.GetRequest{Key: key})
				require.NoError(t, err)
				require.JSONEq(t, enabledMethods, got.GetData().GetValue(), "a refused delete removes nothing")

				_, err = admin.Delete(t.Context(), req)
				require.NoError(t, err)
				got, err = member.Get(t.Context(), &settingsv1.GetRequest{Key: key})
				require.NoError(t, err)
				require.Empty(t, got.GetData().GetValue())
			})
		}
		for name, key := range keyVariants() {
			if key.GetModule() == "" {
				continue // Delete needs a module; nothing can be removed without one.
			}
			t.Run("refused: "+name, func(t *testing.T) {
				_, err := member.Delete(t.Context(), &settingsv1.DeleteRequest{Key: key})
				requireError(t, err, connect.CodePermissionDenied, "")
			})
		}
	})
}

// Ordinary settings keep their rules: a member writes and deletes them with
// any login.
func (s *ProtectedSettingsSuite) TestOrdinarySettingsAreUnaffected() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		p := s.api(t, dep)
		member := p.person(t.Context(), authz.RoleMember, time.Hour)
		for name, key := range map[string]*settingsv1.Setting{
			"unrelated":             {Name: "theme", Object: "user", ObjectId: "default", Module: "app_ui"},
			"checkout, other topic": {Name: "checkout", Object: "theme", ObjectId: "default", Module: "app_ui"},
			"longer module name":    {Name: "labels", Module: "payment_methods_help"},
		} {
			t.Run(name, func(t *testing.T) {
				_, err := member.Set(t.Context(), &settingsv1.SetRequest{Key: key, Value: "v"})
				require.NoError(t, err)
				_, err = member.Delete(t.Context(), &settingsv1.DeleteRequest{Key: key})
				require.NoError(t, err)
			})
		}
	})
}
