## 2.3.1

- `ReclaimContact` now needs `contact_reclaim`, a permission bound to no role and granted only to the sign-in service's account. It acts only on proof and refuses anything else, for support to resolve.

## 2.3.0

- `ReclaimContact` RPC (`contact_manage`, platform services only): gives a contact whose link was never proven to the person who has just checked a code sent to it.

## 2.2.0

- `EnsureBotProfile` RPC (`bot_profile_ensure`, granted to tenancy's service account only): creates a service account's bot profile under the given id, or returns the existing one.

## 2.1.0

- `ProfileObject.handle`: a stable, unique handle for tagging and selecting a profile (e.g. `peter.bwire`, shown as `@peter.bwire`).
- `GetByHandle` RPC (`profile_view`).
- `Search` with a query starting with `@` matches handles by prefix.

## 2.0.0

- Regenerated with protoc_plugin 25.1 / connect-dart 2.0; requires protobuf ^6.1.0, connectrpc ^2.0.0, Dart ^3.7. WKTs now come from package:protobuf.
- Requires `antinvestor_api_common` ^2.0.0.
- Removed the vendored `google/protobuf` well-known-type copies and the empty `.pbserver.dart` files that protoc_plugin 25 no longer emits.

## 1.55.0

- `ProfileObject.accounts` (`ProfileAccount`: address, family, version, identity_salt_hash, primary).
- `ResolveAccounts` RPC (`account_resolve`, service role only).

## 1.53.0

- Initial tracked release
