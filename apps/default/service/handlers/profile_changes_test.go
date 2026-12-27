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

package handlers_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"buf.build/gen/go/antinvestor/profile/connectrpc/go/v2/profile/v1/profilev1connect"
	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
	"github.com/antinvestor/common/audit"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/authz"
	"github.com/antinvestor/service-profile/apps/default/service/handlers"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/apps/default/tests"
)

// ProfileChangeSuite drives the profile service through its real Connect
// interceptor chain (authentication, tenancy binding, tenancy access,
// function access, audit) with Postgres and Keto.
type ProfileChangeSuite struct {
	tests.ProfileBaseTestSuite
}

func TestProfileChangeSuite(t *testing.T) {
	suite.Run(t, new(ProfileChangeSuite))
}

// tokenAuthenticator stands in for the JWT verifier: each bearer token maps
// to the claims the real verifier would have produced.
type tokenAuthenticator struct {
	claims map[string]*security.AuthenticationClaims
}

func (a *tokenAuthenticator) Authenticate(
	ctx context.Context, token string, _ ...security.AuthOption,
) (context.Context, error) {
	c, ok := a.claims[token]
	if !ok {
		return ctx, errors.New("unknown token")
	}
	copied := *c
	return copied.ClaimsToContext(ctx), nil
}

// principal is one caller of the service.
type principal struct {
	token     string
	profileID string
	headers   map[string]string
}

type changeFixture struct {
	t      *testing.T
	svc    *frame.Service
	auth   *tokenAuthenticator
	client profilev1connect.ProfileServiceClient

	homeTenant, homePart string

	service principal
	victim  principal
	// victimContacts holds the detail of each contact on the victim.
	victimContacts []string
}

// prodMemberGrants are the partition grants a member holds before the
// containment change in the deployed policy: enough to pass every
// partition check on contacts and profile updates.
//
//nolint:gochecknoglobals // test fixture
var prodMemberGrants = []string{
	authz.PermissionProfileView, authz.PermissionProfileUpdate, authz.PermissionContactsManage,
}

func (s *ProfileChangeSuite) newChangeFixture(t *testing.T, dep *definition.DependencyOption) *changeFixture {
	ctx, svc := s.CreateService(t, dep)
	cfg, ok := svc.Config().(*config.ProfileConfig)
	require.True(t, ok)

	auth := &tokenAuthenticator{claims: map[string]*security.AuthenticationClaims{}}
	interceptors, checker, err := handlers.NewServerInterceptors(
		ctx, auth, svc.SecurityManager().GetAuthorizer(ctx), audit.NewInterceptor("service_profile", nil))
	require.NoError(t, err)

	impl := handlers.NewProfileServer(ctx, svc, testDEK(t, cfg), s.GetNotificationCli(t),
		checker, tests.NewTestDeriver(t))
	server := connect.NewServer(interceptors...)
	profilev1connect.RegisterProfileServiceHandler(server, impl)

	f := &changeFixture{
		t: t, svc: svc, auth: auth,
		client:     profilev1connect.NewProfileServiceClient(connect.NewClient(connectinprocess.New(server))),
		homeTenant: util.IDString(), homePart: util.IDString(),
	}

	// The platform service: an internal service account holding the
	// service role, as service-authentication and the payment service do.
	f.service = f.addServiceAccount(ctx, f.homeTenant, f.homePart, security.ConstantSystemInternalRole)

	victimContact := randomEmail("victim")
	created, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
		Type: profilev1.ProfileType_PERSON, Contact: victimContact,
	})
	require.NoError(t, err)
	f.victim = f.addPerson(ctx, created.GetData().GetId(), f.homeTenant, f.homePart, "", prodMemberGrants...)
	f.victimContacts = []string{victimContact}
	return f
}

func randomEmail(prefix string) string {
	return fmt.Sprintf("%s.%s@changes.testing.com", prefix, strings.ToLower(util.RandomAlphaNumericString(10)))
}

func (f *changeFixture) register(c *security.AuthenticationClaims) string {
	token := util.RandomAlphaNumericString(24)
	f.auth.claims[token] = c
	return token
}

// grant writes the partition role tuple plus a granted_* tuple for each
// permission.
func (f *changeFixture) grant(ctx context.Context, tenantID, partitionID, profileID, role string, perms []string) {
	path := tenantID + "/" + partitionID
	tuples := []security.RelationTuple{{
		Object:   security.ObjectRef{Namespace: authz.NamespaceProfile, ID: path},
		Relation: role,
		Subject:  security.SubjectRef{Namespace: authz.NamespaceProfileUser, ID: profileID},
	}}
	for _, p := range perms {
		tuples = append(tuples, security.RelationTuple{
			Object:   security.ObjectRef{Namespace: authz.NamespaceProfile, ID: path},
			Relation: authz.GrantedRelation(p),
			Subject:  security.SubjectRef{Namespace: authz.NamespaceProfileUser, ID: profileID},
		})
	}
	require.NoError(f.t, f.svc.SecurityManager().GetAuthorizer(ctx).WriteTuples(ctx, tuples))
}

// addPerson registers a signed-in person with access to the partition and
// the given role (none when role is empty) plus extra grants.
func (f *changeFixture) addPerson(
	ctx context.Context, profileID, tenantID, partitionID, role string, extra ...string,
) principal {
	auth := f.svc.SecurityManager().GetAuthorizer(ctx)
	require.NoError(f.t, auth.WriteTuple(ctx, authz.BuildAccessTuple(tenantID+"/"+partitionID, profileID)))
	perms := append([]string{}, extra...)
	if role != "" {
		perms = append(perms, authz.RolePermissions()[role]...)
	} else {
		role = authz.RoleMember
	}
	f.grant(ctx, tenantID, partitionID, profileID, role, perms)

	c := &security.AuthenticationClaims{
		TenantID: tenantID, PartitionID: partitionID,
		AccessID: util.IDString(), SessionID: util.IDString(), DeviceID: "device",
		Roles: []string{"user"},
	}
	c.Subject = profileID
	return principal{token: f.register(c), profileID: profileID}
}

// withRoles replaces the roles on p's token.
func (f *changeFixture) withRoles(p principal, roles ...string) {
	f.auth.claims[p.token].Roles = roles
}

// addServiceAccount registers a service account holding the service role
// in the partition. role is "internal" for a platform service and
// "external" for a partner account.
func (f *changeFixture) addServiceAccount(ctx context.Context, tenantID, partitionID, role string) principal {
	profileID := "bot-" + util.RandomAlphaNumericString(10)
	auth := f.svc.SecurityManager().GetAuthorizer(ctx)
	path := tenantID + "/" + partitionID
	require.NoError(f.t, auth.WriteTuple(ctx, authz.BuildServiceAccessTuple(path, profileID)))
	f.grant(ctx, tenantID, partitionID, profileID, authz.RoleService, authz.RolePermissions()[authz.RoleService])

	c := &security.AuthenticationClaims{
		TenantID: tenantID, PartitionID: partitionID, ProfileID: profileID,
		Roles: []string{role},
		Ext:   map[string]any{"service_account_id": util.IDString()},
	}
	c.Subject = "client-" + util.RandomAlphaNumericString(8)
	c.NormalizeIdentity()
	return principal{token: f.register(c), profileID: profileID}
}

// as returns a client context carrying p's bearer token and headers.
func (f *changeFixture) as(ctx context.Context, p principal) context.Context {
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Authorization", "Bearer "+p.token)
	for k, v := range p.headers {
		info.RequestHeader().Set(k, v)
	}
	return ctx
}

func (f *changeFixture) victimProfile(ctx context.Context) *profilev1.ProfileObject {
	got, err := f.client.GetById(f.as(ctx, f.service), &profilev1.GetByIdRequest{Id: f.victim.profileID})
	require.NoError(f.t, err)
	return got.GetData()
}

func (f *changeFixture) contactID(ctx context.Context, detail string) string {
	for _, c := range f.victimProfile(ctx).GetContacts() {
		if c.GetDetail() == detail {
			return c.GetId()
		}
	}
	f.t.Fatalf("victim has no contact %s", detail)
	return ""
}

// addVictimContact links a second contact to the victim through the
// platform service.
func (f *changeFixture) addVictimContact(ctx context.Context) string {
	detail := randomEmail("second")
	_, err := f.client.AddContact(f.as(ctx, f.service), &profilev1.AddContactRequest{
		Id: f.victim.profileID, Contact: detail,
	})
	require.NoError(f.t, err)
	f.victimContacts = append(f.victimContacts, detail)
	return detail
}

// waitForVerification waits until the queued verification is stored.
func (f *changeFixture) waitForVerification(ctx context.Context, verificationID string) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, err := f.client.CheckVerification(f.as(ctx, f.service), &profilev1.CheckVerificationRequest{
			Id: verificationID, Code: "-",
		})
		if err == nil {
			return
		}
		require.Equal(f.t, connect.CodeNotFound, connect.CodeOf(err), "unexpected error: %v", err)
		time.Sleep(100 * time.Millisecond)
	}
	f.t.Fatalf("verification %s was never stored", verificationID)
}

func props(t *testing.T, m map[string]any) *structpb.Struct {
	st, err := structpb.NewStruct(m)
	require.NoError(t, err)
	return st
}

// TestProfileChangesNeedTheOwner: a member, admin or owner of the profile's
// own partition, an admin of another partition, a partner service account
// and a caller sending tenancy override headers can change nothing on
// another person's profile.
func (s *ProfileChangeSuite) TestProfileChangesNeedTheOwner() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()

		second := f.addVictimContact(ctx)
		secondID := f.contactID(ctx, second)

		// The victim's own roster entry and relationship.
		victimRosterGrant := []string{authz.PermissionRosterManage, authz.PermissionRelationshipsManage}
		f.grant(ctx, f.homeTenant, f.homePart, f.victim.profileID, authz.RoleMember, victimRosterGrant)
		roster, err := f.client.AddRoster(f.as(ctx, f.victim), &profilev1.AddRosterRequest{
			Data: []*profilev1.RawContact{{Contact: randomEmail("friend")}},
		})
		require.NoError(t, err)
		require.Len(t, roster.GetData(), 1)
		rosterID := roster.GetData()[0].GetId()

		rel, err := f.client.AddRelationship(f.as(ctx, f.victim), &profilev1.AddRelationshipRequest{
			Id:     util.IDString(),
			Parent: "Profile", ParentId: f.victim.profileID,
			Child: "Profile", ChildId: util.IDString(), Type: profilev1.RelationshipType_MEMBER,
		})
		require.NoError(t, err)
		relationshipID := rel.GetData().GetId()

		otherTenant, otherPart := util.IDString(), util.IDString()
		newProfile := func(prefix string) string {
			created, cErr := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: randomEmail(prefix),
			})
			require.NoError(t, cErr)
			return created.GetData().GetId()
		}

		member := f.addPerson(ctx, newProfile("member"), f.homeTenant, f.homePart, "", prodMemberGrants...)
		admin := f.addPerson(ctx, newProfile("admin"), f.homeTenant, f.homePart, authz.RoleAdmin)
		owner := f.addPerson(ctx, newProfile("owner"), f.homeTenant, f.homePart, authz.RoleOwner)
		foreignAdmin := f.addPerson(ctx, newProfile("foreign"), otherTenant, otherPart, authz.RoleAdmin)
		partner := f.addServiceAccount(ctx, f.homeTenant, f.homePart, "external")
		overriding := f.addPerson(ctx, newProfile("override"), otherTenant, otherPart, authz.RoleOwner)
		overriding.headers = map[string]string{
			"X-Tenant-Id": f.homeTenant, "X-Partition-Id": f.homePart, "X-Access-Id": util.IDString(),
		}

		// A root partition owner: people there carry the internal role but
		// are not service accounts.
		rootTenant, rootPart := util.IDString(), util.IDString()
		rootOwner := f.addPerson(ctx, newProfile("root"), rootTenant, rootPart, authz.RoleOwner)
		f.withRoles(rootOwner, security.ConstantSystemInternalRole)
		rootOverriding := f.addPerson(ctx, newProfile("rootover"), rootTenant, rootPart, authz.RoleOwner)
		f.withRoles(rootOverriding, security.ConstantSystemInternalRole)
		rootOverriding.headers = map[string]string{
			"X-Tenant-Id": f.homeTenant, "X-Partition-Id": f.homePart, "X-Access-Id": util.IDString(),
		}

		callers := []struct {
			name string
			p    principal
		}{
			{name: "member of the profile's partition", p: member},
			{name: "admin of the profile's partition", p: admin},
			{name: "owner of the profile's partition", p: owner},
			{name: "admin of another partition", p: foreignAdmin},
			{name: "partner service account", p: partner},
			{name: "owner sending tenancy override headers", p: overriding},
			{name: "root partition owner", p: rootOwner},
			{name: "root partition owner sending tenancy override headers", p: rootOverriding},
		}

		for _, caller := range callers {
			t.Run(caller.name, func(t *testing.T) {
				cctx := f.as(ctx, caller.p)
				evil := randomEmail("evil")

				changes := []refusedChange{
					{name: "Update", call: func() error {
						_, cErr := f.client.Update(cctx, &profilev1.UpdateRequest{
							Id: f.victim.profileID, Properties: props(t, map[string]any{"au_name": "Changed"}),
						})
						return cErr
					}},
					{name: "AddContact", call: func() error {
						_, cErr := f.client.AddContact(cctx, &profilev1.AddContactRequest{
							Id: f.victim.profileID, Contact: evil,
						})
						return cErr
					}},
					{name: "AddAddress", call: func() error {
						_, cErr := f.client.AddAddress(cctx, &profilev1.AddAddressRequest{
							Id: f.victim.profileID,
							Address: &profilev1.AddressObject{
								Id:      util.IDString(),
								Extra:   "near the main market",
								Name:    "elsewhere",
								Country: "KEN",
								City:    "Nairobi",
							},
						})
						return cErr
					}},
					{name: "RemoveContact", call: func() error {
						_, cErr := f.client.RemoveContact(cctx, &profilev1.RemoveContactRequest{Id: secondID})
						return cErr
					}},
					{name: "CreateContactVerification with a chosen code", call: func() error {
						_, cErr := f.client.CreateContactVerification(cctx, &profilev1.CreateContactVerificationRequest{
							Id: util.IDString(), ContactId: secondID, Code: "123456",
						})
						return cErr
					}},
					{name: "CreateContactVerification", call: func() error {
						_, cErr := f.client.CreateContactVerification(cctx, &profilev1.CreateContactVerificationRequest{
							Id: util.IDString(), ContactId: secondID,
						})
						return cErr
					}},
					{name: "GetContacts", call: func() error {
						r, cErr := f.client.GetContacts(cctx, &profilev1.GetContactsRequest{Ids: []string{secondID}})
						if cErr == nil && len(r.GetData()) == 0 {
							return connect.NewError(connect.CodePermissionDenied, "not readable")
						}
						return cErr
					}},
					{name: "AddRelationship", call: func() error {
						_, cErr := f.client.AddRelationship(cctx, &profilev1.AddRelationshipRequest{
							Id:     caller.p.profileID,
							Parent: "Profile", ParentId: f.victim.profileID,
							Child: "Profile", ChildId: caller.p.profileID, Type: profilev1.RelationshipType_MEMBER,
						})
						return cErr
					}},
					{name: "DeleteRelationship", call: func() error {
						_, cErr := f.client.DeleteRelationship(cctx, &profilev1.DeleteRelationshipRequest{
							Id: relationshipID, ParentId: f.victim.profileID,
						})
						return cErr
					}},
					{name: "RemoveRoster", call: func() error {
						_, cErr := f.client.RemoveRoster(cctx, &profilev1.RemoveRosterRequest{Id: rosterID})
						return cErr
					}},
					{name: "Merge", call: func() error {
						_, cErr := f.client.Merge(cctx, &profilev1.MergeRequest{
							Id: caller.p.profileID, Mergeid: f.victim.profileID,
						})
						return cErr
					}},
				}
				assertRefused(t, changes)

				after := f.victimProfile(ctx)
				assert.NotEqual(t, "Changed", after.GetProperties().AsMap()["au_name"])
				assert.Empty(t, after.GetAddresses())
				details := make([]string, 0, len(after.GetContacts()))
				for _, c := range after.GetContacts() {
					details = append(details, c.GetDetail())
				}
				assert.ElementsMatch(t, f.victimContacts, details, "the victim's contacts changed")

				_, lookupErr := f.client.GetByContact(
					f.as(ctx, f.service),
					&profilev1.GetByContactRequest{Contact: evil},
				)
				require.Error(t, lookupErr, "a contact added by someone else resolves")

				rels := listRelationships(ctx, t, f, f.victim)
				assert.Contains(t, rels, relationshipID, "the victim's relationship was removed")
				assert.NotContains(t, rels, caller.p.profileID)

				assert.Equal(t, []string{rosterID}, rosterIDs(ctx, t, f, f.victim), "the victim's roster changed")
			})
		}
	})
}

// refusedChange is one call that must be refused.
type refusedChange struct {
	name string
	call func() error
}

// assertRefused runs every change and expects each to be refused as
// forbidden, before anything else could fail it.
func assertRefused(t *testing.T, changes []refusedChange) {
	t.Helper()
	for _, change := range changes {
		err := change.call()
		if err == nil {
			t.Errorf("%s on another person's profile succeeded", change.name)
			continue
		}
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%s: %v", change.name, err)
	}
}

// listRelationships lists p's relationships as p.
func listRelationships(ctx context.Context, t *testing.T, f *changeFixture, p principal) []string {
	t.Helper()
	stream, err := f.client.ListRelationship(f.as(ctx, p), &profilev1.ListRelationshipRequest{
		PeerName: "Profile", PeerId: p.profileID, Count: 50,
	})
	require.NoError(t, err)
	var ids []string
	for {
		msg, rErr := stream.Receive()
		if errors.Is(rErr, io.EOF) {
			return ids
		}
		require.NoError(t, rErr)
		for _, r := range msg.GetData() {
			ids = append(ids, r.GetId(), r.GetChildEntry().GetObjectId())
		}
	}
}

func rosterIDs(ctx context.Context, t *testing.T, f *changeFixture, p principal) []string {
	t.Helper()
	stream, err := f.client.SearchRoster(
		f.as(ctx, p),
		&profilev1.SearchRosterRequest{ProfileId: p.profileID, Count: 50},
	)
	require.NoError(t, err)
	var ids []string
	for {
		msg, rErr := stream.Receive()
		if errors.Is(rErr, io.EOF) {
			return ids
		}
		require.NoError(t, rErr)
		for _, r := range msg.GetData() {
			ids = append(ids, r.GetId())
		}
	}
}

// TestVerificationOfAnotherPersonsContact: a code sent to someone else's
// contact cannot be checked by another person, even an owner.
func (s *ProfileChangeSuite) TestVerificationOfAnotherPersonsContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		contactID := f.contactID(ctx, f.victimContacts[0])

		sent, err := f.client.CreateContactVerification(f.as(ctx, f.service),
			&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID, Code: "246810"})
		require.NoError(t, err)
		f.waitForVerification(ctx, sent.GetId())

		created, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("owner"),
		})
		require.NoError(t, err)
		owner := f.addPerson(ctx, created.GetData().GetId(), f.homeTenant, f.homePart, authz.RoleOwner,
			authz.PermissionContactsManage)

		_, err = f.client.CheckVerification(f.as(ctx, owner), &profilev1.CheckVerificationRequest{
			Id: sent.GetId(), Code: "246810",
		})
		require.Error(t, err)
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})
}

// TestCreateWithAnExistingContactKeepsItsOwner: an owner creating a profile
// with a contact the platform already holds, linked to someone or not yet
// linked, neither claims it nor learns whose it is.
func (s *ProfileChangeSuite) TestCreateWithAnExistingContactKeepsItsOwner() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()

		ownerProfile, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("owner"),
		})
		require.NoError(t, err)
		owner := f.addPerson(ctx, ownerProfile.GetData().GetId(), f.homeTenant, f.homePart, authz.RoleOwner)

		// A contact an integration created before its owner signed up.
		unlinked := randomEmail("unlinked")
		standalone, err := f.client.CreateContact(f.as(ctx, f.service),
			&profilev1.CreateContactRequest{Contact: unlinked})
		require.NoError(t, err)

		testCases := []struct {
			name    string
			contact string
		}{
			{name: "contact linked to a person", contact: f.victimContacts[0]},
			{name: "contact with no profile yet", contact: unlinked},
			{name: "contact with no profile yet, by id", contact: standalone.GetData().GetId()},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				created, cErr := f.client.Create(f.as(ctx, owner), &profilev1.CreateRequest{
					Type: profilev1.ProfileType_PERSON, Contact: tc.contact,
				})
				require.Error(t, cErr)
				assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(cErr))
				assert.Empty(t, created.GetData().GetId(), "the existing profile was disclosed")
			})
		}

		resolved, err := f.client.GetByContact(f.as(ctx, f.service),
			&profilev1.GetByContactRequest{Contact: f.victimContacts[0]})
		require.NoError(t, err)
		assert.Equal(t, f.victim.profileID, resolved.GetData().GetId())

		stillUnlinked, err := f.client.GetByContact(f.as(ctx, f.service),
			&profilev1.GetByContactRequest{Contact: unlinked})
		require.NoError(t, err)
		assert.Empty(t, stillUnlinked.GetData().GetId(), "the unlinked contact was claimed")
	})
}

// TestSelfServiceChanges: a person holding no partition grant changes their
// own profile, contacts, verification, relationships and roster, signed in
// to the partition their profile was created in or to another one.
func (s *ProfileChangeSuite) TestSelfServiceChanges() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()

		testCases := []struct {
			name      string
			partition string
		}{
			{name: "signed in to the home partition", partition: f.homePart},
			{name: "signed in to a product partition", partition: util.IDString()},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				created, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
					Type: profilev1.ProfileType_PERSON, Contact: randomEmail("self"),
				})
				require.NoError(t, err)
				me := f.addPerson(ctx, created.GetData().GetId(), f.homeTenant, tc.partition, "")
				f.selfServiceFlow(ctx, t, me)
			})
		}
	})
}

func (f *changeFixture) selfServiceFlow(ctx context.Context, t *testing.T, me principal) {
	mctx := f.as(ctx, me)

	updated, err := f.client.Update(mctx, &profilev1.UpdateRequest{
		Id: me.profileID, Properties: props(t, map[string]any{"au_name": "Self Named"}),
	})
	require.NoError(t, err)
	assert.Equal(t, "Self Named", updated.GetData().GetProperties().AsMap()["au_name"])

	added := randomEmail("added")
	withContact, err := f.client.AddContact(mctx, &profilev1.AddContactRequest{Id: me.profileID, Contact: added})
	require.NoError(t, err)
	require.NotEmpty(t, withContact.GetVerificationId())
	for _, c := range withContact.GetData().GetContacts() {
		require.NotEqual(t, added, c.GetDetail(), "the contact joined the profile before it was verified")
	}
	addedID := f.unlinkedContactID(ctx, added)

	// A request that names no profile adds to the caller's own.
	_, err = f.client.AddContact(mctx, &profilev1.AddContactRequest{Contact: randomEmail("unnamed")})
	require.NoError(t, err)

	_, err = f.client.CreateContactVerification(mctx, &profilev1.CreateContactVerificationRequest{
		Id: util.IDString(), ContactId: addedID, Code: "111111",
	})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "a person chose their own code")

	f.waitForVerification(ctx, withContact.GetVerificationId())
	checked, err := f.client.CheckVerification(mctx, &profilev1.CheckVerificationRequest{
		Id: withContact.GetVerificationId(), Code: "not-the-code",
	})
	require.NoError(t, err)
	assert.False(t, checked.GetSuccess())
	f.unlinkedContactID(ctx, added)

	code := f.storedVerification(ctx, withContact.GetVerificationId()).Code
	checked, err = f.client.CheckVerification(mctx, &profilev1.CheckVerificationRequest{
		Id: withContact.GetVerificationId(), Code: code,
	})
	require.NoError(t, err)
	require.True(t, checked.GetSuccess())
	f.waitForLink(ctx, added, me.profileID)
	assert.Equal(t, models.ContactLinkedAfterVerification, f.storedContact(ctx, addedID).LinkSource)

	_, err = f.client.CreateContact(mctx, &profilev1.CreateContactRequest{Contact: randomEmail("standalone")})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "people add contacts with AddContact")

	victimContact := f.contactID(ctx, f.victimContacts[0])
	read, err := f.client.GetContacts(mctx, &profilev1.GetContactsRequest{Ids: []string{addedID, victimContact}})
	require.NoError(t, err)
	require.Len(t, read.GetData(), 1, "a person read a contact that is not theirs")
	assert.Equal(t, addedID, read.GetData()[0].GetId())
	assert.Equal(t, []string{victimContact}, read.GetMissingIds())

	removed, err := f.client.RemoveContact(mctx, &profilev1.RemoveContactRequest{Id: addedID})
	require.NoError(t, err)
	remaining := removed.GetData().GetContacts()
	require.Len(t, remaining, 1)
	_, err = f.client.RemoveContact(mctx, &profilev1.RemoveContactRequest{Id: remaining[0].GetId()})
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "the last contact was removed")

	_, err = f.client.AddAddress(mctx, &profilev1.AddAddressRequest{
		Id: me.profileID, Address: &profilev1.AddressObject{
			Id: util.IDString(), Extra: "near the main market", Name: "home", Country: "KEN", City: "Nairobi",
		},
	})
	require.NoError(t, err)

	rel, err := f.client.AddRelationship(mctx, &profilev1.AddRelationshipRequest{
		Id:     util.IDString(),
		Parent: "Profile", ParentId: me.profileID,
		Child: "Profile", ChildId: util.IDString(), Type: profilev1.RelationshipType_MEMBER,
	})
	require.NoError(t, err)
	_, err = f.client.DeleteRelationship(mctx, &profilev1.DeleteRelationshipRequest{Id: rel.GetData().GetId()})
	require.NoError(t, err)

	roster, err := f.client.AddRoster(mctx, &profilev1.AddRosterRequest{
		Data: []*profilev1.RawContact{{Contact: randomEmail("friend")}},
	})
	require.NoError(t, err)
	_, err = f.client.RemoveRoster(mctx, &profilev1.RemoveRosterRequest{Id: roster.GetData()[0].GetId()})
	require.NoError(t, err)
	assert.Empty(t, rosterIDs(ctx, t, f, me))
}

// TestPlatformServiceChanges: a platform service changes any profile under
// its grant, as service-authentication, payments and identity do.
func (s *ProfileChangeSuite) TestPlatformServiceChanges() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)

		_, err := f.client.Update(sctx, &profilev1.UpdateRequest{
			Id: f.victim.profileID, Properties: props(t, map[string]any{"au_name": "Service Named"}),
		})
		require.NoError(t, err)

		second := f.addVictimContact(ctx)
		secondID := f.contactID(ctx, second)

		sent, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
			Id: util.IDString(), ContactId: secondID, Code: "135790",
		})
		require.NoError(t, err)
		f.waitForVerification(ctx, sent.GetId())
		checked, err := f.client.CheckVerification(sctx, &profilev1.CheckVerificationRequest{
			Id: sent.GetId(), Code: "135790",
		})
		require.NoError(t, err)
		assert.True(t, checked.GetSuccess())

		_, err = f.client.AddAddress(sctx, &profilev1.AddAddressRequest{
			Id: f.victim.profileID,
			Address: &profilev1.AddressObject{
				Id:      util.IDString(),
				Extra:   "near the main market",
				Name:    "office",
				Country: "KEN",
				City:    "Nairobi",
			},
		})
		require.NoError(t, err)

		_, err = f.client.RemoveContact(sctx, &profilev1.RemoveContactRequest{Id: secondID})
		require.NoError(t, err)

		other, err := f.client.Create(sctx, &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("duplicate"),
		})
		require.NoError(t, err)
		merged, err := f.client.Merge(sctx, &profilev1.MergeRequest{
			Id: f.victim.profileID, Mergeid: other.GetData().GetId(),
		})
		require.NoError(t, err)
		assert.Equal(t, f.victim.profileID, merged.GetData().GetId())

		after := f.victimProfile(ctx)
		assert.Equal(t, "Service Named", after.GetProperties().AsMap()["au_name"])
		assert.Len(t, after.GetAddresses(), 1)
		assert.Len(t, after.GetContacts(), 1)
	})
}

// storedContact reads a contact row whatever its tenancy.
func (f *changeFixture) storedContact(ctx context.Context, id string) *models.Contact {
	f.t.Helper()
	dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	c := &models.Contact{}
	require.NoError(f.t, dbPool.DB(tenancy.WithSkipEnforcement(ctx), true).First(c, "id = ?", id).Error)
	return c
}

// unlinkedContactID asserts detail resolves to no profile and returns the
// contact's id.
func (f *changeFixture) unlinkedContactID(ctx context.Context, detail string) string {
	f.t.Helper()
	got, err := f.client.GetByContact(f.as(ctx, f.service), &profilev1.GetByContactRequest{Contact: detail})
	require.NoError(f.t, err)
	require.Empty(f.t, got.GetData().GetId(), "%s resolves to a profile", detail)
	require.Len(f.t, got.GetData().GetContacts(), 1)
	return got.GetData().GetContacts()[0].GetId()
}

// waitForLink waits until detail resolves to profileID.
func (f *changeFixture) waitForLink(ctx context.Context, detail, profileID string) {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		got, err := f.client.GetByContact(f.as(ctx, f.service), &profilev1.GetByContactRequest{Contact: detail})
		require.NoError(f.t, err)
		if got.GetData().GetId() == profileID {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	f.t.Fatalf("%s never linked to %s", detail, profileID)
}

// storedVerification reads a verification row whatever its tenancy.
func (f *changeFixture) storedVerification(ctx context.Context, id string) *models.Verification {
	f.t.Helper()
	dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	v := &models.Verification{}
	require.NoError(f.t, dbPool.DB(tenancy.WithSkipEnforcement(ctx), true).First(v, "id = ?", id).Error)
	return v
}

// TestVerificationChecksAreLimited: after five checks against a verification
// no code succeeds, whoever checks it, including checks made concurrently,
// and the contact is not verified.
func (s *ProfileChangeSuite) TestVerificationChecksAreLimited() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)
		second := f.addVictimContact(ctx)
		contactID := f.contactID(ctx, second)

		sent, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
			Id: util.IDString(), ContactId: contactID, Code: "135790",
		})
		require.NoError(t, err)
		f.waitForVerification(ctx, sent.GetId())

		// waitForVerification spent one check; four more run concurrently.
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				_, _ = f.client.CheckVerification(f.as(ctx, f.service), &profilev1.CheckVerificationRequest{
					Id: sent.GetId(), Code: "000000",
				})
			})
		}
		wg.Wait()

		checked, err := f.client.CheckVerification(sctx, &profilev1.CheckVerificationRequest{
			Id: sent.GetId(), Code: "135790",
		})
		require.NoError(t, err)
		assert.False(t, checked.GetSuccess(), "the right code succeeded after the limit")
		assert.Greater(t, checked.GetCheckAttempts(), int32(5))
		assert.Equal(t, 5, f.storedVerification(ctx, sent.GetId()).Attempts)

		time.Sleep(500 * time.Millisecond)
		for _, c := range f.victimProfile(ctx).GetContacts() {
			if c.GetId() == contactID {
				assert.False(t, c.GetVerified(), "the contact was verified past the limit")
			}
		}
	})
}

// TestSelfServiceCodesAreShortLived: a code a person asks for expires within
// minutes, not the platform default.
func (s *ProfileChangeSuite) TestSelfServiceCodesAreShortLived() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		added, err := f.client.AddContact(f.as(ctx, f.victim), &profilev1.AddContactRequest{
			Id: f.victim.profileID, Contact: randomEmail("short"),
		})
		require.NoError(t, err)
		require.NotEmpty(t, added.GetVerificationId())
		f.waitForVerification(ctx, added.GetVerificationId())

		lifetime := time.Until(f.storedVerification(ctx, added.GetVerificationId()).ExpiresAt)
		assert.Positive(t, lifetime)
		assert.LessOrEqual(t, lifetime, 15*time.Minute, "a person's code lasts as long as a platform code")

		// A platform service asking without an expiry keeps the long default.
		contactID := f.contactID(ctx, f.victimContacts[0])
		sent, err := f.client.CreateContactVerification(f.as(ctx, f.service),
			&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
		require.NoError(t, err)
		f.waitForVerification(ctx, sent.GetId())
		assert.Greater(t, time.Until(f.storedVerification(ctx, sent.GetId()).ExpiresAt), time.Hour)

		// A code the person asks for on a contact of theirs is short too.
		own, err := f.client.CreateContactVerification(f.as(ctx, f.victim),
			&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
		require.NoError(t, err)
		f.waitForVerification(ctx, own.GetId())
		ownLifetime := time.Until(f.storedVerification(ctx, own.GetId()).ExpiresAt)
		assert.Positive(t, ownLifetime)
		assert.LessOrEqual(t, ownLifetime, 15*time.Minute)
	})
}

// TestCreateContactNeedsTheGrant: a platform service without contact_manage
// in its partition cannot create contacts.
func (s *ProfileChangeSuite) TestCreateContactNeedsTheGrant() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()

		profileID := "bot-" + util.RandomAlphaNumericString(10)
		path := f.homeTenant + "/" + f.homePart
		require.NoError(t, f.svc.SecurityManager().GetAuthorizer(ctx).
			WriteTuple(ctx, authz.BuildServiceAccessTuple(path, profileID)))
		c := &security.AuthenticationClaims{
			TenantID: f.homeTenant, PartitionID: f.homePart, ProfileID: profileID,
			Roles: []string{security.ConstantSystemInternalRole},
			Ext:   map[string]any{"service_account_id": util.IDString()},
		}
		c.Subject = profileID
		ungranted := principal{token: f.register(c), profileID: profileID}

		_, err := f.client.CreateContact(f.as(ctx, ungranted), &profilev1.CreateContactRequest{
			Contact: randomEmail("ungranted"),
		})
		require.Error(t, err)
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

		_, err = f.client.CreateContact(f.as(ctx, f.service), &profilev1.CreateContactRequest{
			Contact: randomEmail("granted"),
		})
		require.NoError(t, err)
	})
}

// TestMergeIsForPlatformServices: a partner service account holding
// profile_merge in the partition cannot merge.
func (s *ProfileChangeSuite) TestMergeIsForPlatformServices() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		partner := f.addServiceAccount(ctx, f.homeTenant, f.homePart, "external")
		f.grant(ctx, f.homeTenant, f.homePart, partner.profileID, authz.RoleService,
			[]string{authz.PermissionProfilesMerge})

		other, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("other"),
		})
		require.NoError(t, err)

		_, err = f.client.Merge(f.as(ctx, partner), &profilev1.MergeRequest{
			Id: other.GetData().GetId(), Mergeid: f.victim.profileID,
		})
		require.Error(t, err)
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		assert.Equal(t, f.victim.profileID, f.victimProfile(ctx).GetId(), "the victim was merged away")
	})
}

// TestRemovingContactsKeepsOne: removing all of a profile's contacts at the
// same time leaves one of them.
func (s *ProfileChangeSuite) TestRemovingContactsKeepsOne() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		for range 15 {
			f.addVictimContact(ctx)
		}

		ids := make([]string, 0, len(f.victimContacts))
		for _, d := range f.victimContacts {
			ids = append(ids, f.contactID(ctx, d))
		}
		require.Len(t, ids, 16)

		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Go(func() {
				<-start
				_, _ = f.client.RemoveContact(f.as(ctx, f.victim), &profilev1.RemoveContactRequest{Id: id})
			})
		}
		close(start)
		wg.Wait()
		assert.NotEmpty(t, f.victimProfile(ctx).GetContacts(), "concurrent removals left the profile without a contact")
	})
}

// TestNewCodeReplacesEarlierCodes: asking for a new code ends the earlier
// ones for that contact.
func (s *ProfileChangeSuite) TestNewCodeReplacesEarlierCodes() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		contactID := f.contactID(ctx, f.victimContacts[0])

		first, err := f.client.CreateContactVerification(f.as(ctx, f.victim),
			&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
		require.NoError(t, err)
		f.waitForVerification(ctx, first.GetId())
		firstCode := f.storedVerification(ctx, first.GetId()).Code

		second, err := f.client.CreateContactVerification(f.as(ctx, f.victim),
			&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
		require.NoError(t, err)
		f.waitForVerification(ctx, second.GetId())
		secondCode := f.storedVerification(ctx, second.GetId()).Code

		old, err := f.client.CheckVerification(f.as(ctx, f.victim),
			&profilev1.CheckVerificationRequest{Id: first.GetId(), Code: firstCode})
		require.NoError(t, err)
		assert.False(t, old.GetSuccess(), "an earlier code still works after a new one was issued")

		current, err := f.client.CheckVerification(f.as(ctx, f.victim),
			&profilev1.CheckVerificationRequest{Id: second.GetId(), Code: secondCode})
		require.NoError(t, err)
		assert.True(t, current.GetSuccess())
	})
}

// TestCodeRequestsAreLimited: a person can ask for three codes per contact
// and five overall every 15 minutes; codes AddContact sends count, and a
// refused AddContact writes nothing. Platform services are not limited.
func (s *ProfileChangeSuite) TestCodeRequestsAreLimited() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		vctx := f.as(ctx, f.victim)

		detail := randomEmail("limited")
		_, err := f.client.AddContact(vctx, &profilev1.AddContactRequest{Id: f.victim.profileID, Contact: detail})
		require.NoError(t, err)
		contactID := f.unlinkedContactID(ctx, detail)
		request := func(p principal) error {
			_, rErr := f.client.CreateContactVerification(f.as(ctx, p),
				&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
			return rErr
		}
		require.NoError(t, request(f.victim))
		require.NoError(t, request(f.victim))
		err = request(f.victim)
		require.Error(t, err, "a fourth code for one contact within 15 minutes")
		assert.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

		for range 5 {
			require.NoError(t, request(f.service), "platform services are not limited")
		}

		// Per person: three codes so far (the refused one is not counted);
		// two more contacts make five, and the next is refused and its
		// contact not added.
		for range 2 {
			_, err = f.client.AddContact(vctx, &profilev1.AddContactRequest{
				Id: f.victim.profileID, Contact: randomEmail("more"),
			})
			require.NoError(t, err)
		}
		refused := randomEmail("refused")
		_, err = f.client.AddContact(vctx, &profilev1.AddContactRequest{Id: f.victim.profileID, Contact: refused})
		require.Error(t, err)
		assert.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
		_, err = f.client.GetByContact(f.as(ctx, f.service), &profilev1.GetByContactRequest{Contact: refused})
		require.Error(t, err, "a refused AddContact still wrote the contact")
	})
}

// TestContactsLinkOnlyAfterVerification: a contact a person adds, or names
// when creating a profile, resolves to no profile until a code sent to it is
// checked; one that belongs to someone else is refused; a contact linked
// elsewhere meanwhile is never moved; platform services still link at once.
func (s *ProfileChangeSuite) TestContactsLinkOnlyAfterVerification() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		vctx := f.as(ctx, f.victim)

		t.Run("a contact that belongs to someone else is refused", func(t *testing.T) {
			other, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: randomEmail("taken"),
			})
			require.NoError(t, err)
			taken := other.GetData().GetContacts()[0].GetDetail()

			_, err = f.client.AddContact(vctx, &profilev1.AddContactRequest{Id: f.victim.profileID, Contact: taken})
			require.Error(t, err)
			assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
			f.waitForLink(ctx, taken, other.GetData().GetId())
		})

		t.Run("a verified contact linked elsewhere meanwhile is not moved", func(t *testing.T) {
			detail := randomEmail("contested")
			added, err := f.client.AddContact(
				vctx,
				&profilev1.AddContactRequest{Id: f.victim.profileID, Contact: detail},
			)
			require.NoError(t, err)
			f.waitForVerification(ctx, added.GetVerificationId())

			// Its owner signs in first: the sign-in service links it.
			owner, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: detail,
			})
			require.NoError(t, err)

			code := f.storedVerification(ctx, added.GetVerificationId()).Code
			checked, err := f.client.CheckVerification(vctx, &profilev1.CheckVerificationRequest{
				Id: added.GetVerificationId(), Code: code,
			})
			if err == nil {
				assert.True(t, checked.GetSuccess())
			} else {
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			}
			time.Sleep(500 * time.Millisecond)
			f.waitForLink(ctx, detail, owner.GetData().GetId())
			assert.Equal(t, models.ContactLinkedByService,
				f.storedContact(ctx, owner.GetData().GetContacts()[0].GetId()).LinkSource)
		})

		t.Run("a profile an owner creates does not claim its contact", func(t *testing.T) {
			ownerProfile, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: randomEmail("owner"),
			})
			require.NoError(t, err)
			owner := f.addPerson(ctx, ownerProfile.GetData().GetId(), f.homeTenant, f.homePart, authz.RoleOwner)

			detail := randomEmail("invited")
			created, err := f.client.Create(f.as(ctx, owner), &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: detail,
			})
			require.NoError(t, err)
			assert.Empty(t, created.GetData().GetContacts())
			f.unlinkedContactID(ctx, detail)
		})

		t.Run("platform services link at once and report how", func(t *testing.T) {
			detail := f.addVictimContact(ctx)
			contactID := f.contactID(ctx, detail)
			assert.Equal(t, models.ContactLinkedByService, f.storedContact(ctx, contactID).LinkSource)
			for _, c := range f.victimProfile(ctx).GetContacts() {
				assert.Equal(t, models.ContactLinkedByService,
					c.GetExtra().AsMap()[models.ContactLinkSourceKey], c.GetDetail())
			}
		})
	})
}

// TestLinkSourceIsSetByTheServerOnly: a person cannot choose how their
// contact is reported as linked by sending link_source in its extras.
func (s *ProfileChangeSuite) TestLinkSourceIsSetByTheServerOnly() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		vctx := f.as(ctx, f.victim)

		detail := randomEmail("claimed")
		extras, err := structpb.NewStruct(map[string]any{models.ContactLinkSourceKey: models.ContactLinkedByService})
		require.NoError(t, err)
		added, err := f.client.AddContact(vctx, &profilev1.AddContactRequest{
			Id: f.victim.profileID, Contact: detail, Extras: extras,
		})
		require.NoError(t, err)
		contactID := f.unlinkedContactID(ctx, detail)
		stored := f.storedContact(ctx, contactID)
		assert.Equal(t, models.ContactLinkPending, stored.LinkSource)
		assert.NotContains(t, stored.Properties, models.ContactLinkSourceKey)

		f.waitForVerification(ctx, added.GetVerificationId())
		code := f.storedVerification(ctx, added.GetVerificationId()).Code
		checked, err := f.client.CheckVerification(vctx, &profilev1.CheckVerificationRequest{
			Id: added.GetVerificationId(), Code: code,
		})
		require.NoError(t, err)
		require.True(t, checked.GetSuccess())
		f.waitForLink(ctx, detail, f.victim.profileID)
		for _, c := range f.victimProfile(ctx).GetContacts() {
			if c.GetId() == contactID {
				assert.Equal(
					t,
					models.ContactLinkedAfterVerification,
					c.GetExtra().AsMap()[models.ContactLinkSourceKey],
				)
			}
		}
	})
}

// TestOthersCannotUseUpAContactsCodes: another person trying someone's
// contact again and again does not use up its code quota.
func (s *ProfileChangeSuite) TestOthersCannotUseUpAContactsCodes() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		target := f.victimContacts[0]
		contactID := f.contactID(ctx, target)

		created, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("other"),
		})
		require.NoError(t, err)
		other := f.addPerson(ctx, created.GetData().GetId(), f.homeTenant, f.homePart, "")
		for range 12 {
			_, err = f.client.AddContact(f.as(ctx, other), &profilev1.AddContactRequest{
				Id: other.profileID, Contact: target,
			})
			require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
			_, err = f.client.CreateContactVerification(f.as(ctx, other),
				&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		}

		for range 3 {
			_, err = f.client.CreateContactVerification(f.as(ctx, f.victim),
				&profilev1.CreateContactVerificationRequest{Id: util.IDString(), ContactId: contactID})
			require.NoError(t, err, "the owner's code quota was used up by someone else")
		}
	})
}

// TestLinkSourceBackfill: links made before sources were recorded become
// verified when their code was checked, service when an identity-provider
// sign-in created them with the profile, and legacy otherwise. It changes
// nothing on a second run.
func (s *ProfileChangeSuite) TestLinkSourceBackfill() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		db := dbPool.DB(tenancy.WithSkipEnforcement(ctx), false)

		ownerProfile, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("owner"),
		})
		require.NoError(t, err)
		owner := f.addPerson(ctx, ownerProfile.GetData().GetId(), f.homeTenant, f.homePart, authz.RoleOwner)

		createAs := func(p principal, prefix, src string) (string, string) {
			props, propsErr := structpb.NewStruct(map[string]any{"src": src})
			require.NoError(t, propsErr)
			created, createErr := f.client.Create(f.as(ctx, p), &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: randomEmail(prefix), Properties: props,
			})
			require.NoError(t, createErr)
			if len(created.GetData().GetContacts()) == 0 {
				return created.GetData().GetId(), ""
			}
			return created.GetData().GetId(), created.GetData().GetContacts()[0].GetId()
		}
		create := func(prefix, src string) (string, string) { return createAs(f.service, prefix, src) }
		_, codeChecked := create("code", "direct")
		_, checkedBeforeCodesWereProof := create("oldcode", "direct")
		_, checkedBeforeThePolicyWasLive := create("gapcode", "direct")
		// An owner's profile with a provider src: the src came from the request.
		ownerMadeProfile, _ := createAs(owner, "ownermade", "google")
		_, provider := create("provider", "google")
		changedSrcProfile, changedSrc := create("changed", "google")
		_, plain := create("plain", "direct")
		twoContactsProfile, firstOfTwo := create("two", "google")
		second := randomEmail("second")
		_, err = f.client.AddContact(
			f.as(ctx, f.service),
			&profilev1.AddContactRequest{Id: twoContactsProfile, Contact: second},
		)
		require.NoError(t, err)
		got, err := f.client.GetByContact(f.as(ctx, f.service), &profilev1.GetByContactRequest{Contact: second})
		require.NoError(t, err)
		secondOfTwo := ""
		for _, c := range got.GetData().GetContacts() {
			if c.GetDetail() == second {
				secondOfTwo = c.GetId()
			}
		}
		// As it would have been linked before contacts waited for their code.
		standalone, err := f.client.CreateContact(f.as(ctx, f.service),
			&profilev1.CreateContactRequest{Contact: randomEmail("ownermade-contact")})
		require.NoError(t, err)
		ownerMade := standalone.GetData().GetId()
		require.NoError(
			t,
			db.Exec("UPDATE contacts SET profile_id = ? WHERE id = ?", ownerMadeProfile, ownerMade).Error,
		)
		ids := []string{
			codeChecked, checkedBeforeCodesWereProof, checkedBeforeThePolicyWasLive, provider, changedSrc, plain,
			firstOfTwo, secondOfTwo, ownerMade,
		}

		// Make them look like links from before sources were recorded.
		require.NoError(t, db.Exec("UPDATE contacts SET link_source = '' WHERE id IN ?", ids).Error)
		verify := func(contactID string, at time.Time) {
			v := &models.Verification{
				ContactID:  contactID,
				Code:       "000000",
				ExpiresAt:  at.Add(time.Hour),
				VerifiedAt: at,
			}
			v.ID = util.IDString()
			require.NoError(t, db.Create(v).Error)
			require.NoError(t, db.Exec("UPDATE contacts SET verification_id = ? WHERE id = ?", v.ID, contactID).Error)
		}
		verify(codeChecked, time.Now().UTC())
		verify(checkedBeforeCodesWereProof, repository.VerificationTrustedSince.Add(-time.Hour))
		// After the policy change merged, before it was certainly in force.
		verify(checkedBeforeThePolicyWasLive, time.Date(2026, time.December, 18, 15, 0, 0, 0, time.UTC))
		_, err = f.client.Update(f.as(ctx, f.service), &profilev1.UpdateRequest{
			Id: changedSrcProfile, Properties: props(t, map[string]any{"src": "google"}),
		})
		require.NoError(t, err)

		contacts := repository.NewContactRepository(ctx, dbPool, f.svc.WorkManager())
		_, err = contacts.BackfillLinkSources(ctx, f.service.profileID)
		require.NoError(t, err)

		assert.Equal(t, models.ContactLinkedAfterVerification, f.storedContact(ctx, codeChecked).LinkSource)
		assert.Equal(t, models.ContactLinkedBeforeSources, f.storedContact(ctx, checkedBeforeCodesWereProof).LinkSource,
			"a code checked before codes were proof is not proof")
		gap := f.storedContact(ctx, checkedBeforeThePolicyWasLive)
		assert.Equal(t, models.ContactLinkedBeforeSources, gap.LinkSource,
			"a code checked before the policy was certainly in force is not proof")
		assert.Equal(t, models.ContactLinkedByService, f.storedContact(ctx, provider).LinkSource)
		assert.Equal(t, models.ContactLinkedBeforeSources, f.storedContact(ctx, changedSrc).LinkSource,
			"a profile whose src was changed later is not trusted as a provider sign-in")
		assert.Equal(t, models.ContactLinkedBeforeSources, f.storedContact(ctx, plain).LinkSource)
		assert.Equal(t, models.ContactLinkedBeforeSources, f.storedContact(ctx, ownerMade).LinkSource,
			"a provider src set by an owner's request is not a sign-in record")
		assert.Equal(t, models.ContactLinkedBeforeSources, f.storedContact(ctx, firstOfTwo).LinkSource,
			"a provider profile holding more contacts cannot tell which one the sign-in created")
		assert.Equal(t, models.ContactLinkedBeforeSources, f.storedContact(ctx, secondOfTwo).LinkSource)

		// Running it again changes none of them. Only this test's contacts
		// are checked: other tests share the database.
		before := make(map[string]string, len(ids))
		for _, id := range ids {
			before[id] = f.storedContact(ctx, id).LinkSource
		}
		_, err = contacts.BackfillLinkSources(ctx, f.service.profileID)
		require.NoError(t, err)
		for _, id := range ids {
			assert.Equal(t, before[id], f.storedContact(ctx, id).LinkSource, "the backfill is not idempotent")
		}
	})
}

// TestOwnersSignInBeatsAPendingClaim: someone adds another person's email
// to their own profile and never checks the code; when the email's owner
// signs in through the sign-in service, the owner gets their own profile
// and the claim is dropped.
func (s *ProfileChangeSuite) TestOwnersSignInBeatsAPendingClaim() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)

		attackerProfile, err := f.client.Create(sctx, &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("claimer"),
		})
		require.NoError(t, err)
		attacker := f.addPerson(ctx, attackerProfile.GetData().GetId(), f.homeTenant, f.homePart, "")

		email := randomEmail("owner")
		_, err = f.client.AddContact(f.as(ctx, attacker), &profilev1.AddContactRequest{
			Id: attacker.profileID, Contact: email,
		})
		require.NoError(t, err)
		contactID := f.unlinkedContactID(ctx, email)

		// The sign-in service's code flow for the email's owner.
		sent, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
			Id: util.IDString(), ContactId: contactID, Code: "246800", DurationToExpire: "15m",
		})
		require.NoError(t, err)
		f.waitForVerification(ctx, sent.GetId())
		checked, err := f.client.CheckVerification(sctx, &profilev1.CheckVerificationRequest{
			Id: sent.GetId(), Code: "246800",
		})
		require.NoError(t, err)
		require.True(t, checked.GetSuccess())
		time.Sleep(500 * time.Millisecond)

		created, err := f.client.Create(sctx, &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: contactID,
		})
		require.NoError(t, err)
		require.NotEqual(t, attacker.profileID, created.GetData().GetId(),
			"the owner's sign-in landed in the claimer's profile")
		f.waitForLink(ctx, email, created.GetData().GetId())
		stored := f.storedContact(ctx, contactID)
		assert.Equal(t, models.ContactLinkedByService, stored.LinkSource)
		assert.Empty(t, stored.PendingProfileID)
	})
}

// TestPendingClaimsAreExclusiveAndChecked: one person waits on a contact at
// a time until the wait is stale; a waiting person cannot check a code the
// platform issued; a pending link never lands on a contact linked meanwhile.
func (s *ProfileChangeSuite) TestPendingClaimsAreExclusiveAndChecked() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)
		dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		db := dbPool.DB(tenancy.WithSkipEnforcement(ctx), false)

		newPerson := func(prefix string) principal {
			created, err := f.client.Create(sctx, &profilev1.CreateRequest{
				Type: profilev1.ProfileType_PERSON, Contact: randomEmail(prefix),
			})
			require.NoError(t, err)
			return f.addPerson(ctx, created.GetData().GetId(), f.homeTenant, f.homePart, "")
		}
		first, second := newPerson("first"), newPerson("second")

		email := randomEmail("shared")
		_, err := f.client.AddContact(
			f.as(ctx, first),
			&profilev1.AddContactRequest{Id: first.profileID, Contact: email},
		)
		require.NoError(t, err)
		contactID := f.unlinkedContactID(ctx, email)

		_, err = f.client.AddContact(
			f.as(ctx, second),
			&profilev1.AddContactRequest{Id: second.profileID, Contact: email},
		)
		require.Error(t, err, "a second person displaced a fresh wait")
		assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
		assert.Equal(t, first.profileID, f.storedContact(ctx, contactID).PendingProfileID)

		// A platform-issued code is not the waiting person's to check.
		platformCode, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
			Id: util.IDString(), ContactId: contactID, Code: "135790",
		})
		require.NoError(t, err)
		f.waitForVerification(ctx, platformCode.GetId())
		_, err = f.client.CheckVerification(f.as(ctx, first), &profilev1.CheckVerificationRequest{
			Id: platformCode.GetId(), Code: "135790",
		})
		require.Error(t, err)
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

		// A stale wait can be taken over.
		require.NoError(t, db.Exec("UPDATE contacts SET pending_since = ? WHERE id = ?",
			time.Now().UTC().Add(-models.ContactPendingTakeover-time.Minute), contactID).Error)
		_, err = f.client.AddContact(
			f.as(ctx, second),
			&profilev1.AddContactRequest{Id: second.profileID, Contact: email},
		)
		require.NoError(t, err)
		assert.Equal(t, second.profileID, f.storedContact(ctx, contactID).PendingProfileID)

		// Linking a pending contact needs it to be linked to nobody.
		contacts := repository.NewContactRepository(ctx, dbPool, f.svc.WorkManager())
		require.NoError(t, db.Exec("UPDATE contacts SET profile_id = ? WHERE id = ?", first.profileID, contactID).Error)
		linked, err := contacts.LinkPending(ctx, contactID, second.profileID)
		require.NoError(t, err)
		assert.False(t, linked)
		assert.Equal(t, first.profileID, f.storedContact(ctx, contactID).ProfileID)
	})
}

// TestCompanyProfileWithoutContact: a platform service creates an institution
// profile with company details and no contact; a person may not create a
// contactless institution profile.
func (s *ProfileChangeSuite) TestCompanyProfileWithoutContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()

		companyProps := props(t, map[string]any{
			"au_name":      "Acme Dairies",
			"website":      "https://acme.example",
			"description":  "A dairy co-operative.",
			"external_ref": "opportunities-ats:company:handler-acme",
		})
		created, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_INSTITUTION, Contact: "company-ref-acme", Properties: companyProps,
		})
		require.NoError(t, err)
		require.Equal(t, profilev1.ProfileType_INSTITUTION, created.GetData().GetType())
		require.Empty(t, created.GetData().GetContacts())

		again, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_INSTITUTION, Contact: "company-ref-acme", Properties: companyProps,
		})
		require.NoError(t, err)
		require.Equal(t, created.GetData().GetId(), again.GetData().GetId())

		ownerProfile, err := f.client.Create(f.as(ctx, f.service), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("company-owner"),
		})
		require.NoError(t, err)
		owner := f.addPerson(ctx, ownerProfile.GetData().GetId(), f.homeTenant, f.homePart, authz.RoleOwner)
		personProps := props(t, map[string]any{
			"au_name":      "Person Made Co",
			"external_ref": "opportunities-ats:company:handler-person-made",
		})
		_, err = f.client.Create(f.as(ctx, owner), &profilev1.CreateRequest{
			Type: profilev1.ProfileType_INSTITUTION, Contact: "company-ref-person", Properties: personProps,
		})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err),
			"a person cannot create a contactless company profile")
	})
}
