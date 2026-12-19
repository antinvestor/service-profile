## 0.5.0

- **Breaking:** built on `material_ui`, `antinvestor_ui_core` 0.10.0 and
  `go_router` 18, with every other dependency at its latest version. Apps must
  import Material from `material_ui` too. Needs Flutter 3.47 or later.

## 0.4.0

- Move to `antinvestor_ui_core` 0.8.0.

## 0.3.0

- **Breaking:** moves to connect-dart 2 and the protobuf 6 runtime:
  `antinvestor_ui_core ^0.6.0`, `antinvestor_api_geolocation ^2.0.0`,
  `antinvestor_api_common ^2.0.0`, `connectrpc ^2.0.0`, `protobuf ^6.1.0`.
  Apps must use the 2.x `antinvestor_api_*` SDKs. No public API changes.

## 0.2.1

- Export AreaPickerField widget

## 0.2.0

- Bump antinvestor_ui_core dependency to ^0.2.0

## 0.1.1

- Migrate providers to Riverpod 3.x Notifier, fix lint warnings and deprecations

## 0.1.0

- Initial release
- Geolocation UI with area/route management, location tracking, geo-events
