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

package business

import (
	"context"
	"errors"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/default/service/events"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
)

// ReclaimWindow is how recently the verification behind a reclaim must have
// been checked.
const ReclaimWindow = 10 * time.Minute

// ErrNotReclaimable answers every reclaim refused for its verification or
// link alike, so the answer does not tell why.
var ErrNotReclaimable = connect.NewError(
	connect.CodeFailedPrecondition, "the contact cannot be reclaimed with this verification")

// ErrReclaimNeedsSupport refuses a reclaim that nothing proves either way:
// the contact stays as it is until support resolves it.
var ErrReclaimNeedsSupport = connect.NewError(
	connect.CodeFailedPrecondition, "the contact cannot be given back automatically; contact support")

// reclaimContext reaches the contact and the profile it is linked to in
// whatever partition they are stored.
func reclaimContext(ctx context.Context) context.Context {
	return tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: events.VerificationPrincipal,
		Reason:      "give a contact to the person who proved it",
		AllowGlobal: true,
	})
}

// ReclaimContact gives a legacy-linked contact to the person who has just
// checked a code the calling service sent to it. It acts only on proof of
// the profile's sign-up contact: the person keeps the profile when the
// contact provably created it, and the contact moves to a new profile for
// them when another contact provably did; the profile it left is told
// through its other contacts. Anything else is refused for support.
func (pb *profileBusiness) ReclaimContact(
	ctx context.Context,
	contactID, verificationID string,
	properties data.JSONMap,
) (*profilev1.ProfileObject, error) {
	if !IsPlatformService(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, "platform services only")
	}
	if err := pb.validateProperties(ctx, properties); err != nil {
		return nil, err
	}

	globalCtx := reclaimContext(ctx)
	contact, err := pb.reclaimTarget(ctx, globalCtx, contactID, verificationID)
	if err != nil {
		return nil, err
	}
	fromProfileID := contact.ProfileID

	outcome, err := pb.contactBusiness.ReclaimOutcome(globalCtx, contactID, fromProfileID)
	if err != nil {
		return nil, reclaimErr(err)
	}
	logger := util.Log(ctx).WithFields(map[string]any{
		"contact_id":      contactID,
		"from_profile_id": fromProfileID,
		"verification_id": verificationID,
	})
	if outcome == repository.ReclaimNeedsSupport {
		logger.Info("audit: a proven legacy contact link was left for support")
		return nil, ErrReclaimNeedsSupport
	}
	keep := outcome == repository.ReclaimKeep

	// The verification is spent before anything changes: of concurrent
	// reclaims with it, one goes on.
	spent, err := pb.contactBusiness.SpendVerificationOnReclaim(ctx, verificationID)
	if err != nil {
		return nil, err
	}
	if !spent {
		return nil, ErrNotReclaimable
	}

	if keep {
		fact := ContactReclaimedFact(ctx, contactID, fromProfileID, fromProfileID, verificationID)
		if err = pb.contactBusiness.ReclaimLegacyLink(
			globalCtx, contactID, fromProfileID, fromProfileID, verificationID, fact); err != nil {
			return nil, reclaimErr(err)
		}
		logger.Info("audit: a legacy contact link was proven and kept")
		return pb.GetByID(globalCtx, fromProfileID)
	}

	p := models.Profile{Properties: properties}
	account, err := pb.createProfileRow(ctx, &p, profilev1.ProfileType_PERSON)
	if err != nil {
		return nil, err
	}
	fact := ContactReclaimedFact(ctx, contactID, fromProfileID, p.GetID(), verificationID)
	if err = pb.contactBusiness.ReclaimLegacyLink(
		globalCtx, contactID, fromProfileID, p.GetID(), verificationID, fact); err != nil {
		logger.WithField("to_profile_id", p.GetID()).WithError(err).
			Warn("audit: a reclaim lost a race; its new profile holds no contact")
		return nil, reclaimErr(err)
	}
	logger.WithField("to_profile_id", p.GetID()).Info("audit: a legacy contact moved to the person who proved it")

	notice := &events.ContactReclaimedNotice{
		ContactID: contactID, FromProfileID: fromProfileID, ReclaimedAt: time.Now().UTC(),
	}
	if emitErr := pb.eventsMan.Emit(ctx, events.ContactReclaimedEventHandlerName, notice); emitErr != nil {
		logger.WithError(emitErr).Error("could not queue telling the profile's contacts of a reclaimed contact")
	}

	contact.ProfileID = p.GetID()
	contact.LinkSource = models.ContactLinkedAfterVerification
	contact.VerificationID = verificationID
	if account != nil && !pb.accountBusiness.Visible(ctx, p.GetID()) {
		account = nil
	}
	return pb.profileFromCreated(&p, contact, account)
}

// reclaimTarget loads the contact a reclaim is for, refusing unless the
// verification can reclaim it and the contact is a legacy link.
func (pb *profileBusiness) reclaimTarget(
	ctx, globalCtx context.Context,
	contactID, verificationID string,
) (*models.Contact, error) {
	verification, err := pb.contactBusiness.GetVerification(ctx, verificationID)
	if err != nil {
		if frame.ErrorIsNotFound(err) {
			return nil, ErrNotReclaimable
		}
		return nil, err
	}
	if !reclaimableBy(verification, contactID, callerSubject(ctx), time.Now()) {
		return nil, ErrNotReclaimable
	}
	contact, err := pb.contactBusiness.GetByID(globalCtx, contactID)
	if err != nil {
		if frame.ErrorIsNotFound(err) {
			return nil, ErrNotReclaimable
		}
		return nil, err
	}
	if contact.ProfileID == "" || contact.LinkSource != models.ContactLinkedBeforeSources {
		return nil, ErrNotReclaimable
	}
	return contact, nil
}

// reclaimableBy reports whether verification can reclaim contactID for
// caller now: it is for that contact, caller is the platform service account
// that issued it, its code was checked within ReclaimWindow and after checks
// became proof, and it was never spent.
func reclaimableBy(v *models.Verification, contactID, caller string, now time.Time) bool {
	return v.ContactID == contactID &&
		v.RequestedBy == "" &&
		caller != "" && v.IssuedBy == caller &&
		v.ReclaimedAt == nil &&
		!v.VerifiedAt.Before(repository.VerificationTrustedSince) &&
		now.Sub(v.VerifiedAt) <= ReclaimWindow
}

// callerSubject is the calling account's profile id.
func callerSubject(ctx context.Context) string {
	claims := security.ClaimsFromContext(ctx)
	if claims == nil {
		return ""
	}
	subject, _ := claims.GetSubject()
	return subject
}

func reclaimErr(err error) error {
	if errors.Is(err, repository.ErrContactNotLinked) || errors.Is(err, repository.ErrProfileChanged) {
		return ErrNotReclaimable
	}
	return err
}
