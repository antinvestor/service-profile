## 0.6.1

- **New:** `profileErrorText()` turns a failed profile call into the server's
  code and message, instead of one generic "check your connection" line in
  the setup and edit screens.
- **New:** `PublicImages.warm(url)` copies a picture into the disk cache that
  `CachedProfileAvatar` reads, so an app can keep avatars available offline.

## 0.6.0

- **New:** `package:antinvestor_ui_profile/my_profile.dart`, the signed-in
  person's own profile for any app: `MyProfileSetupScreen`,
  `MyProfileEditScreen`, `ProfilePhotoSection`, `ProfileImagePicker`,
  `CachedProfileAvatar`, `MyProfileRepository` and `myProfileProvider`, and
  `PublicImages` to upload and delete any picture that opens by its link,
  without the location or other details the camera saved in it. An app
  connects it by overriding `myProfileRepositoryProvider`. On Android, add
  `com.yalantis.ucrop.UCropActivity` to the manifest for cropping.
- **Breaking:** moves to `antinvestor_ui_core` 0.10.0, `material_ui` and
  `go_router` 18. Needs Flutter 3.47 or later.

## 0.5.0

- Move to `antinvestor_ui_core` 0.9.0 (partition configuration wizard).

## 0.4.0

- Move to `antinvestor_ui_core` 0.8.0.

## 0.3.0

- **Breaking:** moves to connect-dart 2 and the protobuf 6 runtime:
  `antinvestor_ui_core ^0.6.0`, `antinvestor_api_profile ^2.0.0`,
  `antinvestor_api_common ^2.0.0`, `connectrpc ^2.0.0`, `protobuf ^6.1.0`.
  Apps must use the 2.x `antinvestor_api_*` SDKs. No public API changes.
- Struct properties are built from map entries, as protobuf 6 requires.

## 0.2.1

- Add missing image_picker dependency for ProfileResolver

## 0.2.0

- Bump antinvestor_ui_core dependency to ^0.2.0
- Cross-tenant profile reads via SkipTenancyChecksOnClaims
- Append-only property ledger support

## 0.1.1

- Migrate providers from StateNotifier to Notifier (Riverpod 3.x compatibility)
- Fix proto STATE type conflict, SearchRequest import ambiguity
- Fix CommunicationLevel enum value, contact provider return types
- Remove deprecated library name, fix lint warnings

## 0.1.0

- Initial release
- Profile management UI with DataTable, CSV export, contacts, addresses, relationships, roster, merge
