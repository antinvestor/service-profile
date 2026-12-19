import 'dart:async';

import 'package:antinvestor_api_profile/antinvestor_api_profile.dart' as pb;
import 'package:connectrpc/connect.dart' show Code, ConnectException;
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'profile_image_picker.dart';
import 'public_images.dart';

/// The signed-in person, as far as the profile screens need to know.
class MyProfile {
  const MyProfile({required this.id, this.name = '', this.photoUrl});

  final String id;
  final String name;
  final String? photoUrl;
}

/// What was saved. Null means unchanged; an empty [photoUrl] means removed.
class MyProfileUpdate {
  const MyProfileUpdate({this.name, this.photoUrl});

  final String? name;
  final String? photoUrl;
}

/// Reads and saves the signed-in person's own profile.
class MyProfileRepository {
  MyProfileRepository({
    required this.load,
    required this.photos,
    required Future<pb.ProfileServiceClient> Function() profileClient,
    this.onSaved,
  }) : _profileClient = profileClient;

  /// The profile as the app already knows it. Null when signed out.
  final Future<MyProfile?> Function() load;

  /// Where profile photos are kept.
  final PublicImages photos;

  /// Lets the app update its own copy, such as a local database.
  final Future<void> Function(MyProfileUpdate update)? onSaved;

  final Future<pb.ProfileServiceClient> Function() _profileClient;

  /// Saves what changed, and nothing else. [photo] wins over [removePhoto].
  /// The file of a photo that was replaced or removed is deleted.
  Future<void> save({
    String? name,
    PickedImage? photo,
    bool removePhoto = false,
  }) async {
    final me = await load();
    if (me == null) throw StateError('Not signed in');
    final newName = name?.trim();
    final update = MyProfileUpdate(
      name: newName == null || newName.isEmpty || newName == me.name
          ? null
          : newName,
      photoUrl: photo != null
          ? await photos.upload(photo)
          : removePhoto
          ? ''
          : null,
    );
    final values = {'name': ?update.name, 'avatar_url': ?update.photoUrl};
    if (values.isEmpty) return;
    try {
      final client = await _profileClient();
      await client.update(
        pb.UpdateRequest(
          id: me.id,
          properties: pb.Struct(
            fields: [
              for (final MapEntry(:key, :value) in values.entries)
                MapEntry(key, pb.Value(stringValue: value)),
            ],
          ),
        ),
      );
    } on ConnectException catch (e) {
      // Refused, so nothing uses the new photo. After a lost connection the
      // server may still have saved it, so it is kept.
      if (_refused.contains(e.code)) await _deletePhoto(update.photoUrl);
      rethrow;
    }
    await onSaved?.call(update);
    if (update.photoUrl != null) await _deletePhoto(me.photoUrl);
  }

  static const _refused = {
    Code.invalidArgument,
    Code.permissionDenied,
    Code.unauthenticated,
    Code.notFound,
    Code.failedPrecondition,
  };

  /// The profile is already saved, so a failure here is only logged.
  Future<void> _deletePhoto(String? url) async {
    try {
      await photos.delete(url);
    } catch (e) {
      debugPrint('Could not delete the previous profile photo: $e');
    }
  }
}

/// Each app overrides this with its own connection and sign-in.
final myProfileRepositoryProvider = Provider<MyProfileRepository>(
  (ref) => throw UnimplementedError('Override myProfileRepositoryProvider'),
);

/// The signed-in person, to show their name and photo anywhere in the app.
/// The profile screens refresh it after saving.
final myProfileProvider = FutureProvider.autoDispose<MyProfile?>(
  (ref) => ref.watch(myProfileRepositoryProvider).load(),
);
