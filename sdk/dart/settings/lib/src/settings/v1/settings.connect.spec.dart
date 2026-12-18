//
//  Generated code. Do not modify.
//  source: settings/v1/settings.proto
//

import "package:connectrpc/connect.dart" as connect;
import "settings.pb.dart" as settingsv1settings;
import "../../common/v1/common.pb.dart" as commonv1common;

/// SettingsService provides hierarchical configuration management.
/// All RPCs require authentication via Bearer token.
abstract final class SettingsService {
  /// Fully-qualified name of the SettingsService service.
  static const name = 'settings.v1.SettingsService';

  /// Get retrieves a single setting value by its hierarchical key.
  /// Returns the most specific matching setting based on the key hierarchy.
  static const get = connect.Spec(
    '/$name/Get',
    connect.StreamType.unary,
    settingsv1settings.GetRequest.new,
    settingsv1settings.GetResponse.new,
    idempotency: connect.Idempotency.noSideEffects,
  );

  /// List retrieves all settings matching a partial key.
  /// Empty fields in the key act as wildcards.
  static const list = connect.Spec(
    '/$name/List',
    connect.StreamType.server,
    settingsv1settings.ListRequest.new,
    settingsv1settings.ListResponse.new,
    idempotency: connect.Idempotency.noSideEffects,
  );

  /// Search finds settings matching specified criteria.
  /// Supports full-text search and filtering. Secret values are never
  /// returned or matched.
  static const search = connect.Spec(
    '/$name/Search',
    connect.StreamType.server,
    commonv1common.SearchRequest.new,
    settingsv1settings.SearchResponse.new,
    idempotency: connect.Idempotency.noSideEffects,
  );

  /// Set creates or updates a setting value.
  /// Creates a new setting if it doesn't exist, updates if it does. Writing a
  /// secret or protected setting also requires setting_secret_manage.
  static const set = connect.Spec(
    '/$name/Set',
    connect.StreamType.unary,
    settingsv1settings.SetRequest.new,
    settingsv1settings.SetResponse.new,
  );

  /// Delete removes a setting and its value. Deleting a secret or protected
  /// setting also requires setting_secret_manage.
  static const delete = connect.Spec(
    '/$name/Delete',
    connect.StreamType.unary,
    settingsv1settings.DeleteRequest.new,
    settingsv1settings.DeleteResponse.new,
    idempotency: connect.Idempotency.idempotent,
  );

  /// ResolveSecret returns a setting's plaintext value, decrypting it when it
  /// is secret. It is the only RPC that returns a secret value, and is meant
  /// for the service account of the integration that consumes it: no role
  /// holds setting_secret_read, which is granted per service account. Every
  /// call is audited.
  static const resolveSecret = connect.Spec(
    '/$name/ResolveSecret',
    connect.StreamType.unary,
    settingsv1settings.ResolveSecretRequest.new,
    settingsv1settings.ResolveSecretResponse.new,
    idempotency: connect.Idempotency.noSideEffects,
  );
}
