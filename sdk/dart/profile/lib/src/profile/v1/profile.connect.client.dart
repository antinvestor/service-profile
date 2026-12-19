//
//  Generated code. Do not modify.
//  source: profile/v1/profile.proto
//

import "package:connectrpc/connect.dart" as connect;
import "profile.pb.dart" as profilev1profile;
import "profile.connect.spec.dart" as specs;

/// ProfileService manages user and entity profiles.
/// All RPCs require authentication via Bearer token.
extension type ProfileServiceClient (connect.Transport _transport) {
  /// GetById retrieves a profile by its unique ID.
  Future<profilev1profile.GetByIdResponse> getById(
    profilev1profile.GetByIdRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.getById,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// GetByContact retrieves a profile by contact information.
  Future<profilev1profile.GetByContactResponse> getByContact(
    profilev1profile.GetByContactRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.getByContact,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// GetByHandle retrieves a profile by its stable handle.
  Future<profilev1profile.GetByHandleResponse> getByHandle(
    profilev1profile.GetByHandleRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.getByHandle,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Search finds profiles matching specified criteria.
  Stream<profilev1profile.SearchResponse> search(
    profilev1profile.SearchRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).server(
      specs.ProfileService.search,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Merge combines two profiles into one.
  Future<profilev1profile.MergeResponse> merge(
    profilev1profile.MergeRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.merge,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Create creates a new profile.
  Future<profilev1profile.CreateResponse> create(
    profilev1profile.CreateRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.create,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Update updates an existing profile's properties.
  Future<profilev1profile.UpdateResponse> update(
    profilev1profile.UpdateRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.update,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// AddContact adds a new contact to a profile with automatic verification.
  Future<profilev1profile.AddContactResponse> addContact(
    profilev1profile.AddContactRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.addContact,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// CreateContact creates a standalone contact not linked to a profile.
  Future<profilev1profile.CreateContactResponse> createContact(
    profilev1profile.CreateContactRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.createContact,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// GetContacts resolves one or many contacts by id, whether standalone or
  /// attached to a profile. Missing ids are listed in missing_ids; found
  /// contacts are returned in data (order not guaranteed).
  Future<profilev1profile.GetContactsResponse> getContacts(
    profilev1profile.GetContactsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.getContacts,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// CreateContactVerification initiates contact verification.
  Future<profilev1profile.CreateContactVerificationResponse> createContactVerification(
    profilev1profile.CreateContactVerificationRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.createContactVerification,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// CheckVerification verifies a contact using the provided code.
  Future<profilev1profile.CheckVerificationResponse> checkVerification(
    profilev1profile.CheckVerificationRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.checkVerification,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// ReclaimContact gives a contact back to the person who has just proven
  /// they control it, when its link to a profile was made before link
  /// sources were recorded and never proven. It acts only on proof: the link
  /// is confirmed in place when the profile was provably created with the
  /// contact at sign-up; the contact moves to a new profile for that person
  /// when the profile was provably created with a different contact, and the
  /// profile it left is told through its other contacts. Anything else is
  /// refused with FailedPrecondition, for support to resolve. Either change
  /// is recorded as a profile.contact_reclaimed fact. Only the service
  /// account that issued the checked code may call it.
  Future<profilev1profile.ReclaimContactResponse> reclaimContact(
    profilev1profile.ReclaimContactRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.reclaimContact,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// RemoveContact removes a contact from a profile.
  Future<profilev1profile.RemoveContactResponse> removeContact(
    profilev1profile.RemoveContactRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.removeContact,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// SearchRoster searches a user's contact roster.
  Stream<profilev1profile.SearchRosterResponse> searchRoster(
    profilev1profile.SearchRosterRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).server(
      specs.ProfileService.searchRoster,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// AddRoster adds multiple contacts to a user's roster.
  Future<profilev1profile.AddRosterResponse> addRoster(
    profilev1profile.AddRosterRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.addRoster,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// RemoveRoster removes a contact from a user's roster.
  Future<profilev1profile.RemoveRosterResponse> removeRoster(
    profilev1profile.RemoveRosterRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.removeRoster,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// AddAddress adds a new address to a profile.
  Future<profilev1profile.AddAddressResponse> addAddress(
    profilev1profile.AddAddressRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.addAddress,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// AddRelationship creates a relationship between profiles.
  Future<profilev1profile.AddRelationshipResponse> addRelationship(
    profilev1profile.AddRelationshipRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.addRelationship,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// DeleteRelationship removes a relationship between profiles.
  Future<profilev1profile.DeleteRelationshipResponse> deleteRelationship(
    profilev1profile.DeleteRelationshipRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.deleteRelationship,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// ListRelationship lists all relationships for a profile.
  Stream<profilev1profile.ListRelationshipResponse> listRelationship(
    profilev1profile.ListRelationshipRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).server(
      specs.ProfileService.listRelationship,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// GetByIDAndPartition retrieves a profile with partition-scoped properties merged in.
  Future<profilev1profile.GetByIDAndPartitionResponse> getByIDAndPartition(
    profilev1profile.GetByIDAndPartitionRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.getByIDAndPartition,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// PropertyHistory returns the change history for a specific property key on a profile.
  Future<profilev1profile.PropertyHistoryResponse> propertyHistory(
    profilev1profile.PropertyHistoryRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.propertyHistory,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// ResolveAccounts maps chain account addresses to the profiles that own
  /// them. Service-to-service only (account_resolve is bound to ROLE_SERVICE
  /// alone); unknown addresses are omitted from the response.
  Future<profilev1profile.ResolveAccountsResponse> resolveAccounts(
    profilev1profile.ResolveAccountsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.resolveAccounts,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// EnsureBotProfile creates the bot profile a service account acts as,
  /// under the profile id tenancy holds for the account, and returns the
  /// existing one when it is already there. An id held by a profile that is
  /// not a bot is refused. Tenancy calls it from its client sync, so every
  /// service account has its bot profile without a migration.
  Future<profilev1profile.EnsureBotProfileResponse> ensureBotProfile(
    profilev1profile.EnsureBotProfileRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.ProfileService.ensureBotProfile,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }
}
