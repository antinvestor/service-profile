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
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/authz"
	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/apps/default/tests"
	"github.com/antinvestor/service-profile/internal/outbox"
)

const reclaimCode = "482915"

// reclaimFixture is a changeFixture with the sign-in service: an internal
// service account granted contact_reclaim by name and configured as the
// service whose sign-ups prove a profile's first contact.
type reclaimFixture struct {
	*changeFixture
	signIn principal
	db     *gorm.DB
}

func (s *ProfileChangeSuite) newReclaimFixture(t *testing.T, dep *definition.DependencyOption) *reclaimFixture {
	f := s.newChangeFixture(t, dep)
	ctx := t.Context()
	signIn := f.addServiceAccount(ctx, f.homeTenant, f.homePart, security.ConstantSystemInternalRole)
	f.grant(ctx, f.homeTenant, f.homePart, signIn.profileID, authz.RoleService,
		[]string{authz.PermissionContactReclaim})
	cfg, ok := f.svc.Config().(*config.ProfileConfig)
	require.True(t, ok)
	cfg.AuthenticationServiceProfileID = signIn.profileID
	dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	return &reclaimFixture{changeFixture: f, signIn: signIn, db: dbPool.DB(tenancy.WithSkipEnforcement(ctx), false)}
}

// setLink rewrites a contact's link as it would have been stored before
// link sources were recorded, or with the given source.
func (f *changeFixture) setLink(ctx context.Context, contactID, profileID, source string) {
	f.t.Helper()
	dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	require.NoError(f.t, dbPool.DB(tenancy.WithSkipEnforcement(ctx), false).
		Exec("UPDATE contacts SET profile_id = ?, link_source = ?, pending_profile_id = '' WHERE id = ?",
			profileID, source, contactID).Error)
}

// newContact creates a contact linked to no profile.
func (f *reclaimFixture) newContact(ctx context.Context, prefix string) (string, string) {
	f.t.Helper()
	detail := randomEmail(prefix)
	created, err := f.client.CreateContact(f.as(ctx, f.signIn), &profilev1.CreateContactRequest{Contact: detail})
	require.NoError(f.t, err)
	return detail, created.GetData().GetId()
}

// linkedContact creates a contact and links it to profileID with source.
func (f *reclaimFixture) linkedContact(ctx context.Context, profileID, source string) (string, string) {
	f.t.Helper()
	detail, id := f.newContact(ctx, "linked")
	f.setLink(ctx, id, profileID, source)
	return detail, id
}

// codeFrom has p issue a code for the contact and check it. It returns the
// verification id.
func (f *reclaimFixture) codeFrom(ctx context.Context, p principal, contactID string) string {
	f.t.Helper()
	sctx := f.as(ctx, p)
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

// signInCode is the sign-in service's code flow for the contact.
func (f *reclaimFixture) signInCode(ctx context.Context, contactID string) string {
	return f.codeFrom(ctx, f.signIn, contactID)
}

// createdBy has p create a profile for the contact, as a sign-in does.
func (f *reclaimFixture) createdBy(ctx context.Context, p principal, detail string, properties map[string]any) string {
	f.t.Helper()
	req := &profilev1.CreateRequest{Type: profilev1.ProfileType_PERSON, Contact: detail}
	if properties != nil {
		req.Properties = props(f.t, properties)
	}
	created, err := f.client.Create(f.as(ctx, p), req)
	require.NoError(f.t, err)
	return created.GetData().GetId()
}

// signUp is a sign-up by code from before link sources were recorded: the
// sign-in service checks a code for a new contact and creates the profile
// with it, and the link is legacy. It returns the profile and contact ids.
func (f *reclaimFixture) signUp(ctx context.Context) (string, string) {
	f.t.Helper()
	detail, contactID := f.newContact(ctx, "signup")
	f.signInCode(ctx, contactID)
	profileID := f.createdBy(ctx, f.signIn, detail, map[string]any{"src": "direct"})
	var createdBy []string
	require.NoError(f.t, f.db.Table("profiles").Where("id = ?", profileID).Pluck("created_by", &createdBy).Error)
	require.Equal(f.t, []string{f.signIn.profileID}, createdBy, "created_by is the creating account")
	f.setLink(ctx, contactID, profileID, models.ContactLinkedBeforeSources)
	return profileID, contactID
}

// createdAt is when the profile was created.
func (f *reclaimFixture) createdAt(profileID string) time.Time {
	f.t.Helper()
	var at []time.Time
	require.NoError(f.t, f.db.Table("profiles").Where("id = ?", profileID).Pluck("created_at", &at).Error)
	require.Len(f.t, at, 1)
	return at[0]
}

// setCreatedAt moves when the profile was created.
func (f *reclaimFixture) setCreatedAt(profileID string, at time.Time) {
	f.t.Helper()
	require.NoError(f.t, f.db.Exec("UPDATE profiles SET created_at = ? WHERE id = ?", at, profileID).Error)
}

// retire takes a profile out of the sign-in service's sign-ups, so cases
// that run after it see no other sign-up near theirs.
func (f *reclaimFixture) retire(profileID string) {
	f.t.Helper()
	require.NoError(f.t, f.db.Exec("UPDATE profiles SET created_by = 'retired' WHERE id = ?", profileID).Error)
}

// setCodeChecked moves when the contact's codes were checked: the
// verification's verified_at and its successful attempt, once the attempt
// queue has saved it.
func (f *reclaimFixture) setCodeChecked(contactID string, at time.Time) {
	f.t.Helper()
	f.waitForCheckedAttempts(contactID)
	require.NoError(f.t, f.db.Exec("UPDATE verifications SET verified_at = ?, issued_at = ? WHERE contact_id = ?",
		at, at.Add(-time.Minute), contactID).Error)
	f.setAttemptsChecked(contactID, at)
}

// setAttemptsChecked moves only the contact's successful attempts.
func (f *reclaimFixture) setAttemptsChecked(contactID string, at time.Time) {
	f.t.Helper()
	require.NoError(f.t, f.db.Exec(`UPDATE verification_attempts SET created_at = ?
WHERE state = ? AND verification_id IN (SELECT id FROM verifications WHERE contact_id = ?)`,
		at, models.VerificationAttemptSucceeded, contactID).Error)
}

// setExpiresAt moves when the contact's codes expire.
func (f *reclaimFixture) setExpiresAt(contactID string, at time.Time) {
	f.t.Helper()
	require.NoError(f.t, f.db.Exec("UPDATE verifications SET expires_at = ? WHERE contact_id = ?", at, contactID).Error)
}

// waitForCheckedAttempts waits until the attempt queue has saved a
// successful attempt for every checked verification of the contact.
func (f *reclaimFixture) waitForCheckedAttempts(contactID string) {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var missing int64
		require.NoError(f.t, f.db.Raw(`SELECT count(*) FROM verifications v
WHERE v.contact_id = ? AND v.verified_at > ? AND NOT EXISTS (
  SELECT 1 FROM verification_attempts a WHERE a.verification_id = v.id AND a.state = ?)`,
			contactID, time.Unix(0, 0), models.VerificationAttemptSucceeded).Scan(&missing).Error)
		if missing == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	f.t.Fatalf("the checked attempts of contact %s were never saved", contactID)
}

func (f *reclaimFixture) reclaim(
	ctx context.Context, p principal, contactID, verificationID string,
) (*profilev1.ReclaimContactResponse, error) {
	return f.client.ReclaimContact(f.as(ctx, p), &profilev1.ReclaimContactRequest{
		ContactId: contactID, VerificationId: verificationID,
		Properties: props(f.t, map[string]any{"src": "direct"}),
	})
}

// reclaimFacts lists the staged contact_reclaimed facts of a contact.
func (f *reclaimFixture) reclaimFacts(ctx context.Context, contactID string) []*outbox.Event {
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

// requireUnchanged checks that the contact is still a legacy link of
// profileID with nothing recorded.
func (f *reclaimFixture) requireUnchanged(ctx context.Context, contactID, profileID string) {
	f.t.Helper()
	stored := f.storedContact(ctx, contactID)
	assert.Equal(f.t, profileID, stored.ProfileID)
	assert.Equal(f.t, models.ContactLinkedBeforeSources, stored.LinkSource)
	assert.Empty(f.t, f.reclaimFacts(ctx, contactID))
}

// reclaimNotices lists the reclaim notifications sent to a profile.
func (s *ProfileChangeSuite) reclaimNotices(f *reclaimFixture, profileID string) []string {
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
	assert.NotContains(t, err.Error(), "support", "refused as unprovable: %v", err)
}

func requireNeedsSupport(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "unexpected error: %v", err)
	assert.Contains(t, err.Error(), "contact support")
}

// TestReclaimMovesALaterContact: a contact added before link sources were
// recorded to a profile whose sign-up contact is provably another one is
// given to the person who checks the sign-in code sent to it. It moves to a
// new profile for them at once (no wait for the attempt queue), the move is
// recorded once with both profiles, the profile's other contacts are told,
// and the profile keeps them.
func (s *ProfileChangeSuite) TestReclaimMovesALaterContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		ownerID, signUpID := f.signUp(ctx)
		addedDetail, addedID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)

		verificationID := f.signInCode(ctx, addedID)
		got, err := f.reclaim(ctx, f.signIn, addedID, verificationID)
		require.NoError(t, err)
		newProfileID := got.GetData().GetId()
		require.NotEmpty(t, newProfileID)
		require.NotEqual(t, ownerID, newProfileID)
		require.Len(t, got.GetData().GetContacts(), 1)
		assert.Equal(t, addedID, got.GetData().GetContacts()[0].GetId())

		f.waitForLink(ctx, addedDetail, newProfileID)
		stored := f.storedContact(ctx, addedID)
		assert.Equal(t, models.ContactLinkedAfterVerification, stored.LinkSource)
		assert.Equal(t, verificationID, stored.VerificationID)
		assert.Equal(t, ownerID, f.storedContact(ctx, signUpID).ProfileID)

		facts := f.reclaimFacts(ctx, addedID)
		require.Len(t, facts, 1)
		assert.Equal(t, ownerID, facts[0].Payload["from_profile_id"])
		assert.Equal(t, newProfileID, facts[0].Payload["to_profile_id"])
		assert.Equal(t, verificationID, facts[0].Payload["verification_id"])
		assert.Equal(t, true, facts[0].Payload["moved"])
		assert.NotContains(t, facts[0].Payload, "detail")

		require.Eventually(t, func() bool {
			return len(s.reclaimNotices(f, ownerID)) > 0
		}, 10*time.Second, 50*time.Millisecond, "the profile's other contacts were not told")
		assert.Equal(t, []string{signUpID}, s.reclaimNotices(f, ownerID))
	})
}

// TestReclaimKeepsTheSignUpContact: the person who proves the contact a
// profile was provably signed up with keeps the profile: the link is
// confirmed in place, recorded once, and nobody is told. The profile's
// other contacts stay.
func (s *ProfileChangeSuite) TestReclaimKeepsTheSignUpContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		ownerID, signUpID := f.signUp(ctx)
		_, laterID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)

		got, err := f.reclaim(ctx, f.signIn, signUpID, f.signInCode(ctx, signUpID))
		require.NoError(t, err)
		assert.Equal(t, ownerID, got.GetData().GetId(), "the person lost the profile they signed up with")
		assert.Equal(t, ownerID, f.storedContact(ctx, signUpID).ProfileID)
		assert.Equal(t, models.ContactLinkedAfterVerification, f.storedContact(ctx, signUpID).LinkSource)
		assert.Equal(t, ownerID, f.storedContact(ctx, laterID).ProfileID)
		facts := f.reclaimFacts(ctx, signUpID)
		require.Len(t, facts, 1)
		assert.Equal(t, ownerID, facts[0].Payload["from_profile_id"])
		assert.Equal(t, ownerID, facts[0].Payload["to_profile_id"])
		assert.Equal(t, false, facts[0].Payload["moved"])

		time.Sleep(300 * time.Millisecond)
		assert.Empty(t, s.reclaimNotices(f, ownerID), "a profile that kept its contact was told")
	})
}

// TestReclaimActsOnlyOnProof: a reclaim nothing proves either way is refused
// for support and changes nothing, and its code stays unspent. That covers a
// profile's only contact (a removed contact leaves no record), a profile the
// sign-in service did not create, one without a recorded or with a changed
// src, a code that was no sign-up code, a code checked outside the window,
// and two contacts that both look like the sign-up contact.
func (s *ProfileChangeSuite) TestReclaimActsOnlyOnProof() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()

		refused := func(t *testing.T, profileID, contactID string) {
			t.Helper()
			verificationID := f.signInCode(ctx, contactID)
			_, err := f.reclaim(ctx, f.signIn, contactID, verificationID)
			requireNeedsSupport(t, err)
			f.requireUnchanged(ctx, contactID, profileID)
			assert.Nil(t, f.storedVerification(ctx, verificationID).ReclaimedAt, "a refused reclaim spent its code")
		}

		testCases := []struct {
			name  string
			setUp func(t *testing.T) (string, string)
		}{
			{"two contacts that both look like the sign-up contact", func(t *testing.T) (string, string) {
				profileID, signUpID := f.signUp(ctx)
				_, otherID := f.linkedContact(ctx, profileID, models.ContactLinkedBeforeSources)
				lookalike := &models.Verification{
					ContactID: otherID, Code: "000000",
					ExpiresAt:  f.createdAt(profileID).Add(time.Hour),
					IssuedAt:   f.createdAt(profileID).Add(-2 * time.Second),
					VerifiedAt: f.createdAt(profileID).Add(-time.Second),
				}
				lookalike.ID = util.IDString()
				require.NoError(t, f.db.Create(lookalike).Error)
				_ = signUpID
				return profileID, otherID
			}},
			{"the only contact of a profile another service created", func(_ *testing.T) (string, string) {
				detail, id := f.newContact(ctx, "only")
				f.signInCode(ctx, id)
				profileID := f.createdBy(ctx, f.service, detail, map[string]any{"src": "direct"})
				f.setLink(ctx, id, profileID, models.ContactLinkedBeforeSources)
				return profileID, id
			}},
			{"the only contact of a profile created without src", func(_ *testing.T) (string, string) {
				detail, id := f.newContact(ctx, "nosrc")
				f.signInCode(ctx, id)
				profileID := f.createdBy(ctx, f.signIn, detail, nil)
				f.setLink(ctx, id, profileID, models.ContactLinkedBeforeSources)
				return profileID, id
			}},
			{"the sign-up contact of an identity-provider sign-up", func(_ *testing.T) (string, string) {
				// A provider sign-up checks no code; a code checked for the
				// contact just before is a coincidence, not proof.
				detail, id := f.newContact(ctx, "provider")
				f.signInCode(ctx, id)
				profileID := f.createdBy(ctx, f.signIn, detail, map[string]any{"src": "google"})
				f.setLink(ctx, id, profileID, models.ContactLinkedBeforeSources)
				return profileID, id
			}},
			{"a sign-up code issued after the profile was created", func(t *testing.T) (string, string) {
				profileID, id := f.signUp(ctx)
				at := f.createdAt(profileID)
				require.NoError(
					t,
					f.db.Exec("UPDATE verifications SET verified_at = ?, issued_at = ? WHERE contact_id = ?",
						at.Add(-time.Minute), at.Add(repository.CreatedAtPrecision+time.Second), id).Error,
				)
				return profileID, id
			}},
			{"a profile whose src changed later", func(t *testing.T) (string, string) {
				profileID, id := f.signUp(ctx)
				entry := &models.PropertyEntry{ProfileID: profileID, Key: "src", Value: "google"}
				entry.ID = util.IDString()
				require.NoError(t, f.db.Create(entry).Error)
				return profileID, id
			}},
			{"a code issued while the contact had a profile", func(t *testing.T) (string, string) {
				profileID, id := f.signUp(ctx)
				require.NoError(t, f.db.Exec("UPDATE verifications SET profile_id = ? WHERE contact_id = ?",
					profileID, id).Error)
				return profileID, id
			}},
			{"a sign-up code checked before the window", func(_ *testing.T) (string, string) {
				profileID, id := f.signUp(ctx)
				f.setCodeChecked(id, f.createdAt(profileID).Add(-repository.CreationCodeBefore-time.Second))
				return profileID, id
			}},
			{"a sign-up code checked after the profile was created", func(_ *testing.T) (string, string) {
				profileID, id := f.signUp(ctx)
				f.setCodeChecked(id, f.createdAt(profileID).Add(repository.CreatedAtPrecision+time.Second))
				return profileID, id
			}},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				profileID, contactID := tc.setUp(t)
				refused(t, profileID, contactID)
				f.retire(profileID)
			})
		}
	})
}

// TestReclaimWindowBounds: a sign-up code checked within CreationCodeBefore
// before the profile was created, or within its created_at's second,
// proves the sign-up contact.
func (s *ProfileChangeSuite) TestReclaimWindowBounds() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		for name, offset := range map[string]time.Duration{
			"at the start of the window":  -repository.CreationCodeBefore,
			"within the created second":   repository.CreatedAtPrecision - time.Millisecond,
			"a moment before the profile": -time.Millisecond,
		} {
			t.Run(name, func(t *testing.T) {
				profileID, id := f.signUp(ctx)
				f.setCodeChecked(id, f.createdAt(profileID).Add(offset))
				got, err := f.reclaim(ctx, f.signIn, id, f.signInCode(ctx, id))
				require.NoError(t, err)
				assert.Equal(t, profileID, got.GetData().GetId())
				f.retire(profileID)
			})
		}
	})
}

// TestReclaimNeverConfirmsAPlantedContact: a contact whose own sign-up made
// another profile, put on someone's profile before link sources were
// recorded, is never confirmed there. When the sign-in service created that
// profile with its owner's contact, the planted contact moves out to the
// person who proves it and the owner keeps the profile; when someone else
// created it, nothing changes and support decides.
func (s *ProfileChangeSuite) TestReclaimNeverConfirmsAPlantedContact() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()

		// The planter signs up with their own contact first.
		plantedDetail, plantedID := f.newContact(ctx, "planted")
		f.signInCode(ctx, plantedID)
		planterProfile := f.createdBy(ctx, f.signIn, plantedDetail, map[string]any{"src": "direct"})

		// Minutes later the owner signs up; the planted contact is then put
		// on the owner's profile.
		ownerID, ownerContactID := f.signUp(ctx)
		f.setCodeChecked(plantedID, f.createdAt(ownerID).Add(-time.Minute))
		f.setCreatedAt(planterProfile, f.createdAt(ownerID).Add(-50*time.Second))
		f.setLink(ctx, plantedID, ownerID, models.ContactLinkedBeforeSources)

		got, err := f.reclaim(ctx, f.signIn, plantedID, f.signInCode(ctx, plantedID))
		require.NoError(t, err)
		assert.NotEqual(t, ownerID, got.GetData().GetId(), "the planted contact was confirmed on the owner's profile")
		assert.NotEqual(t, planterProfile, got.GetData().GetId())
		assert.Equal(t, ownerID, f.storedContact(ctx, ownerContactID).ProfileID)
		assert.Equal(t, got.GetData().GetId(), f.storedContact(ctx, plantedID).ProfileID)

		// A profile an agent created for someone, with a contact planted on
		// it right after the agent's own sign-up.
		agentDetail, agentContact := f.newContact(ctx, "agent")
		f.signInCode(ctx, agentContact)
		agentProfile := f.createdBy(ctx, f.signIn, agentDetail, map[string]any{"src": "direct"})
		victimDetail, victimContact := f.newContact(ctx, "victim")
		victimID := f.createdBy(ctx, f.service, victimDetail, map[string]any{"src": "direct"})
		f.setLink(ctx, victimContact, victimID, models.ContactLinkedBeforeSources)
		f.setCodeChecked(agentContact, f.createdAt(victimID).Add(-time.Minute))
		f.retire(agentProfile)
		f.setLink(ctx, agentContact, victimID, models.ContactLinkedBeforeSources)

		_, err = f.reclaim(ctx, f.signIn, agentContact, f.signInCode(ctx, agentContact))
		requireNeedsSupport(t, err)
		f.requireUnchanged(ctx, agentContact, victimID)
		f.requireUnchanged(ctx, victimContact, victimID)
	})
}

// TestReclaimNeedsTheCheckedCode: only the sign-in service's account, granted
// contact_reclaim by name, reclaims, and only with a checked code it issued
// itself for that very contact. People of any role, a platform service
// holding the whole service role, partner accounts, a code another service
// issued, a person's own code, an unchecked code and a code for another
// contact change nothing.
func (s *ProfileChangeSuite) TestReclaimNeedsTheCheckedCode() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.signIn)
		ownerID, _ := f.signUp(ctx)
		_, targetID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)
		_, otherID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)
		checked := f.signInCode(ctx, targetID)

		strangerID := f.createdBy(ctx, f.service, randomEmail("stranger"), nil)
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
			{"platform service with the service role", f.service},
			{"partner service account", f.addServiceAccount(ctx, f.homeTenant, f.homePart, "external")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, callErr := f.reclaim(ctx, tc.who, targetID, checked)
				require.Error(t, callErr)
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(callErr), "unexpected error: %v", callErr)
			})
		}

		// A code another service issued, even to an account also granted
		// contact_reclaim.
		other := f.addServiceAccount(ctx, f.homeTenant, f.homePart, security.ConstantSystemInternalRole)
		f.grant(ctx, f.homeTenant, f.homePart, other.profileID, authz.RoleService,
			[]string{authz.PermissionContactReclaim})
		_, err := f.reclaim(ctx, f.signIn, otherID, f.codeFrom(ctx, f.service, otherID))
		requireNotReclaimable(t, err)
		_, err = f.reclaim(ctx, other, targetID, checked)
		requireNotReclaimable(t, err)

		// A code for another contact.
		_, err = f.reclaim(ctx, f.signIn, otherID, checked)
		requireNotReclaimable(t, err)

		// A code that was never checked.
		unchecked, err := f.client.CreateContactVerification(sctx, &profilev1.CreateContactVerificationRequest{
			Id: util.IDString(), ContactId: otherID, Code: reclaimCode,
		})
		require.NoError(t, err)
		f.waitForVerification(ctx, unchecked.GetId())
		_, err = f.reclaim(ctx, f.signIn, otherID, unchecked.GetId())
		requireNotReclaimable(t, err)

		// A wrong code is no check.
		wrong, err := f.client.CheckVerification(sctx, &profilev1.CheckVerificationRequest{
			Id: unchecked.GetId(), Code: "000001",
		})
		require.NoError(t, err)
		require.False(t, wrong.GetSuccess())
		_, err = f.reclaim(ctx, f.signIn, otherID, unchecked.GetId())
		requireNotReclaimable(t, err)

		// A code a person asked for, though checked, is not the platform's.
		personal := f.signInCode(ctx, otherID)
		require.NoError(t, f.db.Exec("UPDATE verifications SET requested_by = ?, issued_by = '' WHERE id = ?",
			strangerID, personal).Error)
		_, err = f.reclaim(ctx, f.signIn, otherID, personal)
		requireNotReclaimable(t, err)

		// An unknown verification.
		_, err = f.reclaim(ctx, f.signIn, targetID, util.IDString())
		requireNotReclaimable(t, err)

		for _, id := range []string{targetID, otherID} {
			f.requireUnchanged(ctx, id, ownerID)
		}
		assert.Equal(t, f.signIn.profileID, f.storedVerification(ctx, checked).IssuedBy)
	})
}

// TestReclaimVerificationIsSpentOnce: a verification reclaims once, even
// when used concurrently; a stale check, or one from before checks became
// proof, reclaims nothing; concurrent reclaims of one contact with
// different codes change it once.
func (s *ProfileChangeSuite) TestReclaimVerificationIsSpentOnce() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		ownerID, _ := f.signUp(ctx)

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
		_, sharedID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)
		shared := f.signInCode(ctx, sharedID)
		won := concurrently(4, func(int) error {
			_, err := f.reclaim(ctx, f.signIn, sharedID, shared)
			return err
		})
		assert.Equal(t, 1, won)
		assert.Len(t, f.reclaimFacts(ctx, sharedID), 1)
		require.NotNil(t, f.storedVerification(ctx, shared).ReclaimedAt)

		// Used again later, even after support has put the link back as it
		// was.
		_, err := f.reclaim(ctx, f.signIn, sharedID, shared)
		requireNotReclaimable(t, err)
		f.setLink(ctx, sharedID, ownerID, models.ContactLinkedBeforeSources)
		_, err = f.reclaim(ctx, f.signIn, sharedID, shared)
		requireNotReclaimable(t, err)
		assert.Len(t, f.reclaimFacts(ctx, sharedID), 1)

		// Different codes for one contact, concurrently.
		_, raceID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)
		codes := []string{f.signInCode(ctx, raceID), f.signInCode(ctx, raceID)}
		won = concurrently(len(codes), func(i int) error {
			_, reclaimErr := f.reclaim(ctx, f.signIn, raceID, codes[i])
			return reclaimErr
		})
		assert.Equal(t, 1, won)
		assert.Len(t, f.reclaimFacts(ctx, raceID), 1)

		// A check older than the reclaim window.
		_, staleID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)
		stale := f.signInCode(ctx, staleID)
		require.NoError(t, f.db.Exec("UPDATE verifications SET verified_at = ? WHERE id = ?",
			time.Now().UTC().Add(-business.ReclaimWindow-time.Minute), stale).Error)
		_, err = f.reclaim(ctx, f.signIn, staleID, stale)
		requireNotReclaimable(t, err)

		// A check from before checks became proof.
		old := f.signInCode(ctx, staleID)
		require.NoError(t, f.db.Exec("UPDATE verifications SET verified_at = ? WHERE id = ?",
			repository.VerificationTrustedSince.Add(-time.Minute), old).Error)
		_, err = f.reclaim(ctx, f.signIn, staleID, old)
		requireNotReclaimable(t, err)
		f.requireUnchanged(ctx, staleID, ownerID)
	})
}

// TestProvenLinksAreNeverReclaimed: contacts linked after a code check or by
// a platform service, and contacts waiting for their code, are not
// reclaimable, whatever code is shown.
func (s *ProfileChangeSuite) TestProvenLinksAreNeverReclaimed() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		ownerID, _ := f.signUp(ctx)
		for _, source := range []string{models.ContactLinkedAfterVerification, models.ContactLinkedByService} {
			t.Run(source, func(t *testing.T) {
				_, id := f.linkedContact(ctx, ownerID, source)
				_, err := f.reclaim(ctx, f.signIn, id, f.signInCode(ctx, id))
				requireNotReclaimable(t, err)
				stored := f.storedContact(ctx, id)
				assert.Equal(t, ownerID, stored.ProfileID)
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
		_, err = f.reclaim(ctx, f.signIn, pendingID, f.signInCode(ctx, pendingID))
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
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		sctx := f.as(ctx, f.service)

		claimerProfile := f.createdBy(ctx, f.service, randomEmail("claimer"), nil)
		claimer := f.addPerson(ctx, claimerProfile, f.homeTenant, f.homePart, "")
		email := randomEmail("owner")
		_, err := f.client.AddContact(f.as(ctx, claimer), &profilev1.AddContactRequest{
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
		assert.True(t, verifiedAt.Equal(f.storedVerification(ctx, verificationID).VerifiedAt),
			"the attempt queue moved when the code was checked")
		stored = f.storedContact(ctx, contactID)
		assert.Empty(t, stored.ProfileID, "the owner's check gave the contact to the person waiting on it")
		assert.Empty(t, stored.PendingProfileID, "the owner's check left the claim waiting")
		got, err := f.client.GetByContact(sctx, &profilev1.GetByContactRequest{Contact: email})
		require.NoError(t, err)
		assert.NotEqual(t, claimer.profileID, got.GetData().GetId())
	})
}

// TestReclaimTakesTheCheckTimeFromTheAttempt: when the sign-up code was
// checked is the time of its successful attempt, generated during the
// check, not a verified_at written later; until the attempt is saved, the
// verified_at written during the check stands in.
func (s *ProfileChangeSuite) TestReclaimTakesTheCheckTimeFromTheAttempt() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()

		t.Run("an attempt outside the window is no proof", func(t *testing.T) {
			profileID, id := f.signUp(ctx)
			f.waitForCheckedAttempts(id)
			f.setAttemptsChecked(id, f.createdAt(profileID).Add(-repository.CreationCodeBefore-time.Minute))
			verificationID := f.signInCode(ctx, id)
			_, err := f.reclaim(ctx, f.signIn, id, verificationID)
			requireNeedsSupport(t, err)
			f.requireUnchanged(ctx, id, profileID)
			f.retire(profileID)
		})

		// Each case stores the sign-up's only successful attempt outside
		// the window and makes it no proof; the check then falls back to
		// verified_at, written during the check, and the link is kept.
		outside := func(profileID string) time.Time {
			return f.createdAt(profileID).Add(-repository.CreationCodeBefore - time.Minute).Truncate(time.Second)
		}
		noProof := []struct {
			name    string
			arrange func(id string, attemptAt time.Time)
		}{
			{name: "an attempt made after the code expired", arrange: func(id string, attemptAt time.Time) {
				f.setExpiresAt(id, attemptAt.Add(-time.Minute))
			}},
			{name: "an attempt in the second the code expired", arrange: func(id string, attemptAt time.Time) {
				// The attempt's time is whole seconds; it may have been
				// made up to a second after the time it records.
				f.setExpiresAt(id, attemptAt.Add(500*time.Millisecond))
			}},
			{name: "an attempt with another code", arrange: func(id string, _ time.Time) {
				require.NoError(t, f.db.Exec(`UPDATE verification_attempts SET data = '000000'
WHERE verification_id IN (SELECT id FROM verifications WHERE contact_id = ?)`, id).Error)
			}},
		}
		for _, tc := range noProof {
			t.Run(tc.name, func(t *testing.T) {
				profileID, id := f.signUp(ctx)
				f.waitForCheckedAttempts(id)
				attemptAt := outside(profileID)
				f.setAttemptsChecked(id, attemptAt)
				tc.arrange(id, attemptAt)
				got, err := f.reclaim(ctx, f.signIn, id, f.signInCode(ctx, id))
				require.NoError(t, err)
				assert.Equal(t, profileID, got.GetData().GetId())
				f.retire(profileID)
			})
		}

		t.Run("an attempt checked before the code expired", func(t *testing.T) {
			profileID, id := f.signUp(ctx)
			f.waitForCheckedAttempts(id)
			attemptAt := outside(profileID)
			f.setAttemptsChecked(id, attemptAt)
			f.setExpiresAt(id, attemptAt.Add(time.Second))
			_, err := f.reclaim(ctx, f.signIn, id, f.signInCode(ctx, id))
			requireNeedsSupport(t, err)
			f.requireUnchanged(ctx, id, profileID)
			f.retire(profileID)
		})

		t.Run("an attempt not saved yet", func(t *testing.T) {
			profileID, id := f.signUp(ctx)
			f.waitForCheckedAttempts(id)
			require.NoError(t, f.db.Exec(`DELETE FROM verification_attempts
WHERE verification_id IN (SELECT id FROM verifications WHERE contact_id = ?)`, id).Error)
			got, err := f.reclaim(ctx, f.signIn, id, f.signInCode(ctx, id))
			require.NoError(t, err)
			assert.Equal(t, profileID, got.GetData().GetId())
			f.retire(profileID)
		})
	})
}

// TestReclaimPreviewCountsWithoutChanging: the preview counts what proving
// each legacy link would do (kept in place, moved, left for support) and
// changes nothing.
func (s *ProfileChangeSuite) TestReclaimPreviewCountsWithoutChanging() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newReclaimFixture(t, dep)
		ctx := t.Context()
		dbPool := f.svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
		repo := repository.NewContactRepository(ctx, dbPool, f.svc.WorkManager())
		// The setup step's context: no claims, no tenancy override.
		preview := func() repository.ReclaimPreview {
			got, err := repo.PreviewReclaims(ctx, f.signIn.profileID, repository.ReclaimPreviewPageSize)
			require.NoError(t, err)
			for _, pageSize := range []int{1, 2, 3} {
				paged, pageErr := repo.PreviewReclaims(ctx, f.signIn.profileID, pageSize)
				require.NoError(t, pageErr)
				require.Equal(t, got, paged, "pages of %d count as one read does", pageSize)
			}
			return got
		}

		before := preview()
		ownerID, signUpID := f.signUp(ctx)
		_, laterID := f.linkedContact(ctx, ownerID, models.ContactLinkedBeforeSources)
		otherID := f.createdBy(ctx, f.signIn, randomEmail("unproven"), nil)
		_, unprovenID := f.linkedContact(ctx, otherID, models.ContactLinkedBeforeSources)
		after := preview()

		assert.Equal(t, repository.ReclaimPreview{
			Keep: before.Keep + 1, Move: before.Move + 1, NeedsSupport: before.NeedsSupport + 1,
		}, after)
		for id, profileID := range map[string]string{signUpID: ownerID, laterID: ownerID, unprovenID: otherID} {
			f.requireUnchanged(ctx, id, profileID)
		}
		f.retire(ownerID)
		f.retire(otherID)
	})
}
