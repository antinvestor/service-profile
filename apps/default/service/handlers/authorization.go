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

package handlers

import (
	"context"
	"strings"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"

	"github.com/antinvestor/service-profile/apps/default/service/authz"
	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/pkg/errorutil"
)

// msgNotOwnProfile refuses a person acting on a profile that is not theirs.
// A role in some partition does not change this: profiles and contacts are
// not partition resources.
const msgNotOwnProfile = "only the profile's owner can change it"

// msgPlatformServiceOnly refuses a change that only platform services make.
const msgPlatformServiceOnly = "this change is made by platform services only"

// authorizeProfileChange lets a person change only their own profile.
// Platform services change any profile under their permission grant.
func (ps *ProfileServer) authorizeProfileChange(ctx context.Context, profileID, permission string) error {
	if business.IsOwnProfile(ctx, profileID) {
		return nil
	}
	if !business.IsPlatformService(ctx) {
		return connect.NewError(connect.CodePermissionDenied, msgNotOwnProfile)
	}
	return ps.checkPermission(ctx, permission)
}

// checkPermission checks a partition permission grant.
func (ps *ProfileServer) checkPermission(ctx context.Context, permission string) error {
	if err := ps.checker.Check(ctx, permission); err != nil {
		return authorizer.ToConnectError(err)
	}
	return nil
}

// authorizePlatformService admits only platform services. The function
// access interceptor has already checked their permission grant.
func authorizePlatformService(ctx context.Context) error {
	if !business.IsPlatformService(ctx) {
		return connect.NewError(connect.CodePermissionDenied, msgPlatformServiceOnly)
	}
	return nil
}

// authorizeOwnedChange admits a platform service, or a person when ownerID
// is their own profile. The function access interceptor has already checked
// the permission grant.
func authorizeOwnedChange(ctx context.Context, ownerID string) error {
	if business.IsPlatformService(ctx) || business.IsOwnProfile(ctx, ownerID) {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, msgNotOwnProfile)
}

// authorizeVerificationRequest admits a platform service, or a person asking
// for a code to be sent to a contact on their own profile. Only platform
// services may choose the code or the expiry: a person who could choose the
// code would not have to receive it.
func (ps *ProfileServer) authorizeVerificationRequest(
	ctx context.Context,
	request *profilev1.CreateContactVerificationRequest,
) (string, error) {
	if business.IsPlatformService(ctx) {
		return "", ps.checkPermission(ctx, authz.PermissionContactsManage)
	}
	if request.GetCode() != "" || request.GetDurationToExpire() != "" {
		return "", connect.NewError(connect.CodePermissionDenied, msgPlatformServiceOnly)
	}
	contact, err := ps.contactBusiness.GetByID(business.OwnerLookupContext(ctx), request.GetContactId())
	if err != nil {
		return "", errorutil.CleanErr(err)
	}
	owner := contactOwner(contact)
	return owner, authorizeOwnedChange(ctx, owner)
}

// authorizeVerificationCheck admits a platform service, or a person checking
// a code sent to a contact on their own profile.
func (ps *ProfileServer) authorizeVerificationCheck(ctx context.Context, verificationID string) (string, error) {
	if business.IsPlatformService(ctx) {
		return "", ps.checkPermission(ctx, authz.PermissionContactsManage)
	}
	lookupCtx := business.OwnerLookupContext(ctx)
	verification, err := ps.contactBusiness.GetVerification(lookupCtx, verificationID)
	if err != nil {
		return "", errorutil.CleanErr(err)
	}
	contact, err := ps.contactBusiness.GetByID(lookupCtx, verification.ContactID)
	if err != nil {
		return "", errorutil.CleanErr(err)
	}
	owner := contactOwner(contact)
	if owner != verification.ProfileID {
		// The code was sent for another profile than the one the contact
		// now belongs to or waits for.
		return "", connect.NewError(connect.CodePermissionDenied, msgNotOwnProfile)
	}
	return owner, authorizeOwnedChange(ctx, owner)
}

// authorizeRelationshipDelete admits a platform service under its grant, or
// a person removing a relationship whose parent is their own profile. It
// returns that profile ("" for a platform service).
func (ps *ProfileServer) authorizeRelationshipDelete(ctx context.Context, relationshipID string) (string, error) {
	if business.IsPlatformService(ctx) {
		return "", ps.checkPermission(ctx, authz.PermissionRelationshipsManage)
	}
	relationship, err := ps.relationshipBusiness.GetByID(business.OwnerLookupContext(ctx), relationshipID)
	if err != nil {
		return "", errorutil.CleanErr(err)
	}
	owner := ""
	if relationship.ParentObject == business.ProfilePeerName {
		owner = relationship.ParentObjectID
	}
	return owner, authorizeOwnedChange(ctx, owner)
}

// contactOwner is the profile a contact belongs to or, while it is linked to
// none, the profile waiting for it.
func contactOwner(contact *models.Contact) string {
	if contact.ProfileID != "" {
		return contact.ProfileID
	}
	return contact.PendingProfileID
}

// subjectOf returns the caller's subject, "" without claims.
func subjectOf(ctx context.Context) string {
	claims := security.ClaimsFromContext(ctx)
	if claims == nil {
		return ""
	}
	sub, _ := claims.GetSubject()
	return sub
}

// readableContactIDs splits ids into those the caller may read and those it
// may not. A platform service reads any contact under its grant; a person
// reads only contacts on their own profile.
func (ps *ProfileServer) readableContactIDs(ctx context.Context, ids []string) ([]string, []string, error) {
	if business.IsPlatformService(ctx) {
		if err := ps.checkPermission(ctx, authz.PermissionContactsManage); err != nil {
			return nil, nil, err
		}
		return ids, nil, nil
	}
	sub := subjectOf(ctx)
	if !business.IsOwnProfile(ctx, sub) {
		return nil, nil, connect.NewError(connect.CodePermissionDenied, msgPlatformServiceOnly)
	}
	contacts, err := ps.contactBusiness.GetByIDs(business.OwnerLookupContext(ctx), ids)
	if err != nil {
		return nil, nil, errorutil.CleanErr(err)
	}
	own := make(map[string]struct{}, len(contacts))
	for _, c := range contacts {
		if c.ProfileID == sub {
			own[c.GetID()] = struct{}{}
		}
	}
	var readable, refused []string
	for _, id := range ids {
		if _, ok := own[id]; ok {
			readable = append(readable, id)
		} else if strings.TrimSpace(id) != "" {
			refused = append(refused, id)
		}
	}
	return readable, refused, nil
}

// msgContactRegistered refuses a person creating a profile for a contact the
// platform already holds, without saying whose it is.
const msgContactRegistered = "the contact is already registered"

// authorizeProfileCreate lets a person holding profile_create (the function
// access interceptor checks it) create a profile only for a contact the
// platform has never seen: an existing contact, linked or not, is never
// claimed by a profile a person creates, and the profile holding it is not
// disclosed. Platform services keep the lookup behaviour sign-up relies on.
func (ps *ProfileServer) authorizeProfileCreate(
	ctx context.Context, profileType profilev1.ProfileType, detail string,
) error {
	if business.IsPlatformService(ctx) {
		return nil
	}
	if strings.TrimSpace(detail) == "" {
		if profileType == profilev1.ProfileType_INSTITUTION {
			return connect.NewError(connect.CodePermissionDenied,
				"company profiles are created by platform services")
		}
		return nil
	}
	lookupCtx := business.OwnerLookupContext(ctx)
	if _, typeErr := business.ContactTypeFromDetail(ctx, detail); typeErr != nil {
		// Not an email or phone number: it can only name a contact by id.
		if _, err := ps.contactBusiness.GetByID(lookupCtx, detail); err == nil {
			return connect.NewError(connect.CodeAlreadyExists, msgContactRegistered)
		}
		return nil
	}
	existing, err := ps.contactBusiness.GetByDetail(lookupCtx, detail)
	if err != nil && !frame.ErrorIsNotFound(err) {
		return errorutil.CleanErr(err)
	}
	if len(existing) > 0 {
		return connect.NewError(connect.CodeAlreadyExists, msgContactRegistered)
	}
	return nil
}
