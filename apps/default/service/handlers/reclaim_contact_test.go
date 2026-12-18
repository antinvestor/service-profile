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
	"sync"
	"testing"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/authz"
	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/apps/default/tests"
	"github.com/antinvestor/service-profile/internal/outbox"
)

const reclaimCode = "482915"

// setLink rewrites a contact's link as it would have been stored before
// link sources were recorded, or with the given source.
func (f *changeFixture) setLink(ctx context.Context, contactID, profileID, source string) {
	f.t.Helper()
	dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	require.NoError(f.t, dbPool.DB(tenancy.WithSkipEnforcement(ctx), false).
		Exec("UPDATE contacts SET profile_id = ?, link_source = ?, pending_profile_id = '' WHERE id = ?",
			profileID, source, contactID).Error)
}

// linkedContact creates a contact and links it to profileID with source.
func (f *changeFixture) linkedContact(ctx context.Context, profileID, source string) (string, string) {
	f.t.Helper()
	detail := randomEmail("linked")
	created, err := f.client.CreateContact(f.as(ctx, f.service), &profilev1.CreateContactRequest{Contact: detail})
	require.NoError(f.t, err)
	f.setLink(ctx, created.GetData().GetId(), profileID, source)
	return detail, created.GetData().GetId()
}

// signInCode runs the sign-in service's code flow for the contact: a code is
// issued and checked. It returns the verification id.
func (f *changeFixture) signInCode(ctx context.Context, contactID string) string {
	f.t.Helper()
	sctx := f.as(ctx, f.service)
	sent, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
		Id: util.IDString(), ContactId: contactID, Code: reclaimCode, DurationToExpire: "15m",
	})
	require.NoError(f.t, err)
	f.waitForVerification(ctx, sent.GetId())
	checked, err := f.client.CheckVerification(sctx, &profilev1.CheckVerificationRequest{
		Id: sent.GetId(), Code: reclaimCode,
	})
	require.NoError(f.t, err)
	require.True(f.t, checked.GetSuccess())
	return sent.GetId()
}

func (f *changeFixture) reclaim(
	ctx context.Context, p principal, contactID, verificationID string,
) (*profilev1.ReclaimContactResponse, error) {
	return f.client.ReclaimContact(f.as(ctx, p), &profilev1.ReclaimContactRequest{
		ContactId: contactID, VerificationId: verificationID,
		Properties: props(f.t, map[string]any{"src": "direct"}),
	})
}

// reclaimFacts lists the staged contact_reclaimed facts of a contact.
func (f *changeFixture) reclaimFacts(ctx context.Context, contactID string) []*outbox.Event {
	f.t.Helper()
	staged, err := tests.StagedFacts(ctx, f.svc, business.FactContactReclaimed)
	require.NoError(f.t, err)
	out := make([]*outbox.Event, 0, len(staged))
	for _, e := range staged {
		if e.Payload["contact_id"] == contactID {
			out = append(out, e)
		}
	}
	return out
}

// reclaimNotices lists the reclaim notifications sent to a profile.
func (s *ProfileChangeSuite) reclaimNotices(f *changeFixture, profileID string) []string {
	cfg, ok := f.svc.Config().(*config.ProfileConfig)
	require.True(f.t, ok)
	var contactIDs []string
	for _, n := range s.Sent.Sent() {
		if n.GetTemplate() == cfg.MessageTemplateContactReclaimed && n.GetRecipient().GetProfileId() == profileID {
			contactIDs = append(contactIDs, n.GetRecipient().GetContactId())
		}
	}
	return contactIDs
}

func requireNotReclaimable(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "unexpected error: %v", err)
}

// TestReclaimMovesALaterContact: a contact added to a profile before link
// sources were recorded is given to the person who checks the sign-in code
// sent to it. It moves to a new profile for them at once (no wait for the
// attempt queue), the move is recorded once with both profiles, the
// profile's other contacts are told, and the profile keeps them.
func (s *ProfileChangeSuite) TestReclaimMovesALaterContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		victimContactID := f.contactID(ctx, f.victimContacts[0])
		f.setLink(ctx, victimContactID, f.victim.profileID, models.ContactLinkedBeforeSources)
		addedDetail, addedID := f.linkedContact(ctx, f.victim.profileID, models.ContactLinkedBeforeSources)

		verificationID := f.signInCode(ctx, addedID)
		got, err := f.reclaim(ctx, f.service, addedID, verificationID)
		require.NoError(t, err)
		newProfileID := got.GetData().GetId()
		require.NotEmpty(t, newProfileID)
		require.NotEqual(t, f.victim.profileID, newProfileID)
		require.Len(t, got.GetData().GetContacts(), 1)
		assert.Equal(t, addedID, got.GetData().GetContacts()[0].GetId())

		f.waitForLink(ctx, addedDetail, newProfileID)
		stored := f.storedContact(ctx, addedID)
		assert.Equal(t, models.ContactLinkedAfterVerification, stored.LinkSource)
		assert.Equal(t, verificationID, stored.VerificationID)
		for _, c := range f.victimProfile(ctx).GetContacts() {
			assert.NotEqual(t, addedID, c.GetId(), "the contact stayed on the profile it was added to")
		}
		assert.Equal(t, f.victim.profileID, f.storedContact(ctx, victimContactID).ProfileID)

		facts := f.reclaimFacts(ctx, addedID)
		require.Len(t, facts, 1)
		assert.Equal(t, f.victim.profileID, facts[0].Payload["from_profile_id"])
		assert.Equal(t, newProfileID, facts[0].Payload["to_profile_id"])
		assert.Equal(t, verificationID, facts[0].Payload["verification_id"])
		assert.Equal(t, true, facts[0].Payload["moved"])
		assert.NotContains(t, facts[0].Payload, "detail")

		require.Eventually(t, func() bool {
			return len(s.reclaimNotices(f, f.victim.profileID)) > 0
		}, 10*time.Second, 50*time.Millisecond, "the profile's other contacts were not told")
		assert.Equal(t, []string{victimContactID}, s.reclaimNotices(f, f.victim.profileID))
	})
}

// TestReclaimKeepsTheSignUpContact: the person who proves a profile's only
// contact, or the contact the profile was created with, keeps the profile:
// the link is confirmed in place, recorded once, and nobody is told. A
// contact added to that profile later still moves.
func (s *ProfileChangeSuite) TestReclaimKeepsTheSignUpContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)
		dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		db := dbPool.DB(tenancy.WithSkipEnforcement(ctx), false)

		// The only contact.
		onlyID := f.contactID(ctx, f.victimContacts[0])
		f.setLink(ctx, onlyID, f.victim.profileID, models.ContactLinkedBeforeSources)
		got, err := f.reclaim(ctx, f.service, onlyID, f.signInCode(ctx, onlyID))
		require.NoError(t, err)
		assert.Equal(t, f.victim.profileID, got.GetData().GetId())
		assert.Equal(t, f.victim.profileID, f.storedContact(ctx, onlyID).ProfileID)
		assert.Equal(t, models.ContactLinkedAfterVerification, f.storedContact(ctx, onlyID).LinkSource)
		facts := f.reclaimFacts(ctx, onlyID)
		require.Len(t, facts, 1)
		assert.Equal(t, f.victim.profileID, facts[0].Payload["from_profile_id"])
		assert.Equal(t, f.victim.profileID, facts[0].Payload["to_profile_id"])
		assert.Equal(t, false, facts[0].Payload["moved"])

		// The sign-up contact of a profile that holds another contact: its
		// code was checked just before the profile was created.
		signUp := randomEmail("signup")
		created, err := f.client.Create(sctx, &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: signUp,
		})
		require.NoError(t, err)
		ownerID := created.GetData().GetId()
		signUpID := created.GetData().GetContacts()[0].GetId()
		f.setLink(ctx, signUpID, ownerID, models.ContactLinkedBeforeSources)
		var createdAt []time.Time
		require.NoError(t, db.Table("profiles").Where("id = ?", ownerID).Pluck("created_at", &createdAt).Error)
		require.Len(t, createdAt, 1)
		signUpCode := &models.Verification{
			ContactID: signUpID, Code: "000000",
			ExpiresAt:  createdAt[0].Add(time.Hour),
			VerifiedAt: createdAt[0].Add(-time.Minute),
		}
		signUpCode.ID = util.IDString()
		require.NoError(t, db.Create(signUpCode).Error)
		laterDetail, laterID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)

		got, err = f.reclaim(ctx, f.service, signUpID, f.signInCode(ctx, signUpID))
		require.NoError(t, err)
		assert.Equal(t, ownerID, got.GetData().GetId(), "the person lost the profile they signed up with")
		assert.Equal(t, ownerID, f.storedContact(ctx, signUpID).ProfileID)
		assert.Equal(t, ownerID, f.storedContact(ctx, laterID).ProfileID)

		// A contact the profile gained later moves.
		got, err = f.reclaim(ctx, f.service, laterID, f.signInCode(ctx, laterID))
		require.NoError(t, err)
		assert.NotEqual(t, ownerID, got.GetData().GetId())
		f.waitForLink(ctx, laterDetail, got.GetData().GetId())

		assert.Empty(t, s.reclaimNotices(f, f.victim.profileID), "a profile that kept its contact was told")
		require.Eventually(t, func() bool {
			return len(s.reclaimNotices(f, ownerID)) > 0
		}, 10*time.Second, 50*time.Millisecond)
		assert.Equal(t, []string{signUpID}, s.reclaimNotices(f, ownerID))
	})
}

// TestReclaimNeedsTheCheckedCode: only a platform service reclaims, and only
// with a checked code it issued for that very contact. People of any role,
// partner accounts, a person's own code, an unchecked code and a code for
// another contact change nothing.
func (s *ProfileChangeSuite) TestReclaimNeedsTheCheckedCode() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)
		_, targetID := f.linkedContact(ctx, f.victim.profileID, models.ContactLinkedBeforeSources)
		_, otherID := f.linkedContact(ctx, f.victim.profileID, models.ContactLinkedBeforeSources)
		checked := f.signInCode(ctx, targetID)

		strangerProfile, err := f.client.Create(sctx, &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("stranger"),
		})
		require.NoError(t, err)
		strangerID := strangerProfile.GetData().GetId()
		for _, tc := range []struct {
			name string
			who  principal
		}{
			{"member", f.addPerson(ctx, strangerID, f.homeTenant, f.homePart, "", prodMemberGrants...)},
			{"admin", f.addPerson(ctx, strangerID, f.homeTenant, f.homePart, authz.RoleAdmin,
				authz.PermissionContactsManage)},
			{"owner", f.addPerson(ctx, strangerID, f.homeTenant, f.homePart, authz.RoleOwner,
				authz.PermissionContactsManage)},
			{"owner with the internal role", func() principal {
				p := f.addPerson(ctx, strangerID, f.homeTenant, f.homePart, authz.RoleOwner,
					authz.PermissionContactsManage)
				f.withRoles(p, security.ConstantSystemInternalRole)
				return p
			}()},
			{"partner service account", f.addServiceAccount(ctx, f.homeTenant, f.homePart, "external")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, callErr := f.reclaim(ctx, tc.who, targetID, checked)
				require.Error(t, callErr)
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(callErr), "unexpected error: %v", callErr)
			})
		}

		// A code for another contact.
		_, err = f.reclaim(ctx, f.service, otherID, checked)
		requireNotReclaimable(t, err)

		// A code that was never checked.
		unchecked, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
			Id: util.IDString(), ContactId: otherID, Code: reclaimCode,
		})
		require.NoError(t, err)
		f.waitForVerification(ctx, unchecked.GetId())
		_, err = f.reclaim(ctx, f.service, otherID, unchecked.GetId())
		requireNotReclaimable(t, err)

		// A wrong code is no check.
		wrong, err := f.client.CheckVerification(sctx, &profilev1.CheckVerificationRequest{
			Id: unchecked.GetId(), Code: "000001",
		})
		require.NoError(t, err)
		require.False(t, wrong.GetSuccess())
		_, err = f.reclaim(ctx, f.service, otherID, unchecked.GetId())
		requireNotReclaimable(t, err)

		// A code a person asked for, though checked, is not the platform's.
		dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		db := dbPool.DB(tenancy.WithSkipEnforcement(ctx), false)
		personal := f.signInCode(ctx, otherID)
		require.NoError(t, db.Exec("UPDATE verifications SET requested_by = ? WHERE id = ?",
			strangerID, personal).Error)
		_, err = f.reclaim(ctx, f.service, otherID, personal)
		requireNotReclaimable(t, err)

		// An unknown verification.
		_, err = f.reclaim(ctx, f.service, targetID, util.IDString())
		requireNotReclaimable(t, err)

		for _, id := range []string{targetID, otherID} {
			stored := f.storedContact(ctx, id)
			assert.Equal(t, f.victim.profileID, stored.ProfileID)
			assert.Equal(t, models.ContactLinkedBeforeSources, stored.LinkSource)
			assert.Empty(t, f.reclaimFacts(ctx, id))
		}
	})
}

// TestReclaimVerificationIsSpentOnce: a verification reclaims once, even
// when used concurrently; a stale check, or one from before checks became
// proof, reclaims nothing; concurrent reclaims of one contact with
// different codes change it once.
func (s *ProfileChangeSuite) TestReclaimVerificationIsSpentOnce() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		db := dbPool.DB(tenancy.WithSkipEnforcement(ctx), false)

		concurrently := func(n int, call func(i int) error) int {
			var wg sync.WaitGroup
			var mu sync.Mutex
			ok := 0
			for i := range n {
				wg.Go(func() {
					if call(i) == nil {
						mu.Lock()
						ok++
						mu.Unlock()
					}
				})
			}
			wg.Wait()
			return ok
		}

		// One verification used concurrently.
		_, sharedID := f.linkedContact(ctx, f.victim.profileID, models.ContactLinkedBeforeSources)
		shared := f.signInCode(ctx, sharedID)
		won := concurrently(4, func(int) error {
			_, err := f.reclaim(ctx, f.service, sharedID, shared)
			return err
		})
		assert.Equal(t, 1, won)
		assert.Len(t, f.reclaimFacts(ctx, sharedID), 1)
		require.NotNil(t, f.storedVerification(ctx, shared).ReclaimedAt)

		// Used again later, even after support has put the link back as it
		// was.
		_, err := f.reclaim(ctx, f.service, sharedID, shared)
		requireNotReclaimable(t, err)
		f.setLink(ctx, sharedID, f.victim.profileID, models.ContactLinkedBeforeSources)
		_, err = f.reclaim(ctx, f.service, sharedID, shared)
		requireNotReclaimable(t, err)
		assert.Len(t, f.reclaimFacts(ctx, sharedID), 1)

		// Different codes for one contact, concurrently.
		_, raceID := f.linkedContact(ctx, f.victim.profileID, models.ContactLinkedBeforeSources)
		codes := []string{f.signInCode(ctx, raceID), f.signInCode(ctx, raceID)}
		won = concurrently(len(codes), func(i int) error {
			_, reclaimErr := f.reclaim(ctx, f.service, raceID, codes[i])
			return reclaimErr
		})
		assert.Equal(t, 1, won)
		assert.Len(t, f.reclaimFacts(ctx, raceID), 1)

		// A check older than the reclaim window.
		_, staleID := f.linkedContact(ctx, f.victim.profileID, models.ContactLinkedBeforeSources)
		stale := f.signInCode(ctx, staleID)
		require.NoError(t, db.Exec("UPDATE verifications SET verified_at = ? WHERE id = ?",
			time.Now().UTC().Add(-business.ReclaimWindow-time.Minute), stale).Error)
		_, err = f.reclaim(ctx, f.service, staleID, stale)
		requireNotReclaimable(t, err)

		// A check from before checks became proof.
		old := f.signInCode(ctx, staleID)
		require.NoError(t, db.Exec("UPDATE verifications SET verified_at = ? WHERE id = ?",
			repository.VerificationTrustedSince.Add(-time.Minute), old).Error)
		_, err = f.reclaim(ctx, f.service, staleID, old)
		requireNotReclaimable(t, err)
		assert.Equal(t, f.victim.profileID, f.storedContact(ctx, staleID).ProfileID)
		assert.Empty(t, f.reclaimFacts(ctx, staleID))
	})
}

// TestProvenLinksAreNeverReclaimed: contacts linked after a code check or by
// a platform service, and contacts waiting for their code, are not
// reclaimable, whatever code is shown.
func (s *ProfileChangeSuite) TestProvenLinksAreNeverReclaimed() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		for _, source := range []string{models.ContactLinkedAfterVerification, models.ContactLinkedByService} {
			t.Run(source, func(t *testing.T) {
				_, id := f.linkedContact(ctx, f.victim.profileID, source)
				_, err := f.reclaim(ctx, f.service, id, f.signInCode(ctx, id))
				requireNotReclaimable(t, err)
				stored := f.storedContact(ctx, id)
				assert.Equal(t, f.victim.profileID, stored.ProfileID)
				assert.Equal(t, source, stored.LinkSource)
				assert.Empty(t, f.reclaimFacts(ctx, id))
			})
		}

		email := randomEmail("waiting")
		_, err := f.client.AddContact(f.as(ctx, f.victim), &profilev1.AddContactRequest{
			Id: f.victim.profileID, Contact: email,
		})
		require.NoError(t, err)
		pendingID := f.unlinkedContactID(ctx, email)
		_, err = f.reclaim(ctx, f.service, pendingID, f.signInCode(ctx, pendingID))
		requireNotReclaimable(t, err)
	})
}

// TestCheckedCodeIsRecordedAtOnce: a successful check is recorded on the
// verification as soon as it is made, and that early record completes
// nobody's pending claim: when the contact's owner checks a code the
// platform sent, the person waiting on the contact still does not get it,
// before or after the attempt queue runs.
func (s *ProfileChangeSuite) TestCheckedCodeIsRecordedAtOnce() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newChangeFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)

		claimerProfile, err := f.client.Create(sctx, &profilev1.CreateRequest{
			Type: profilev1.ProfileType_PERSON, Contact: randomEmail("claimer"),
		})
		require.NoError(t, err)
		claimer := f.addPerson(ctx, claimerProfile.GetData().GetId(), f.homeTenant, f.homePart, "")
		email := randomEmail("owner")
		_, err = f.client.AddContact(f.as(ctx, claimer), &profilev1.AddContactRequest{
			Id: claimer.profileID, Contact: email,
		})
		require.NoError(t, err)
		contactID := f.unlinkedContactID(ctx, email)

		verificationID := f.signInCode(ctx, contactID)
		// No wait: the check is on record before the attempt queue runs.
		verifiedAt := f.storedVerification(ctx, verificationID).VerifiedAt
		assert.WithinDuration(t, time.Now(), verifiedAt, time.Minute)
		stored := f.storedContact(ctx, contactID)
		assert.Empty(t, stored.ProfileID, "the early record linked the contact")

		time.Sleep(500 * time.Millisecond)
		stored = f.storedContact(ctx, contactID)
		assert.Empty(t, stored.ProfileID, "the owner's check gave the contact to the person waiting on it")
		assert.Empty(t, stored.PendingProfileID, "the owner's check left the claim waiting")
		got, err := f.client.GetByContact(sctx, &profilev1.GetByContactRequest{Contact: email})
		require.NoError(t, err)
		assert.NotEqual(t, claimer.profileID, got.GetData().GetId())
	})
}
