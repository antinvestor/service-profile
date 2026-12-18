//
//  Generated code. Do not modify.
//  source: settings/v1/settings.proto
//

import "package:connectrpc/connect.dart" as connect;
import "settings.pb.dart" as settingsv1settings;
import "settings.connect.spec.dart" as specs;
import "../../common/v1/common.pb.dart" as commonv1common;

/// SettingsService provides hierarchical configuration management.
/// All RPCs require authentication via Bearer token.
extension type SettingsServiceClient (connect.Transport _transport) {
  /// Get retrieves a single setting value by its hierarchical key.
  /// Returns the most specific matching setting based on the key hierarchy.
  Future<settingsv1settings.GetResponse> get(
    settingsv1settings.GetRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.SettingsService.get,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// List retrieves all settings matching a partial key.
  /// Empty fields in the key act as wildcards.
  Stream<settingsv1settings.ListResponse> list(
    settingsv1settings.ListRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).server(
      specs.SettingsService.list,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Search finds settings matching specified criteria.
  /// Supports full-text search and filtering. Secret values are never
  /// returned or matched.
  Stream<settingsv1settings.SearchResponse> search(
    commonv1common.SearchRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).server(
      specs.SettingsService.search,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Set creates or updates a setting value.
  /// Creates a new setting if it doesn't exist, updates if it does. Writing a
  /// secret or protected setting also requires setting_secret_manage.
  Future<settingsv1settings.SetResponse> set(
    settingsv1settings.SetRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.SettingsService.set,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Delete removes a setting and its value. Deleting a secret or protected
  /// setting also requires setting_secret_manage.
  Future<settingsv1settings.DeleteResponse> delete(
    settingsv1settings.DeleteRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.SettingsService.delete,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// ResolveSecret returns a setting's plaintext value, decrypting it when it
  /// is secret. It is the only RPC that returns a secret value, and is meant
  /// for the service account of the integration that consumes it: no role
  /// holds setting_secret_read, which is granted per service account. Every
  /// call is audited.
  Future<settingsv1settings.ResolveSecretResponse> resolveSecret(
    settingsv1settings.ResolveSecretRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.SettingsService.resolveSecret,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }
}
