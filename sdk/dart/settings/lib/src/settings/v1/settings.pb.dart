// This is a generated file - do not edit.
//
// Generated from settings/v1/settings.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

import '../../common/v1/common.pb.dart' as $0;

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

/// Setting represents a hierarchical key for configuration lookup.
/// Supports multi-level scoping for flexible configuration management.
class Setting extends $pb.GeneratedMessage {
  factory Setting({
    $core.String? name,
    $core.String? object,
    $core.String? objectId,
    $core.String? lang,
    $core.String? module,
  }) {
    final result = Setting._();
    if (name != null) result.name = name;
    if (object != null) result.object = object;
    if (objectId != null) result.objectId = objectId;
    if (lang != null) result.lang = lang;
    if (module != null) result.module = module;
    return result;
  }

  Setting._();

  factory Setting.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      Setting()..mergeFromBuffer(data, registry);
  factory Setting.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      Setting()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'Setting',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: Setting.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..aOS(2, _omitFieldNames ? '' : 'object')
    ..aOS(3, _omitFieldNames ? '' : 'objectId')
    ..aOS(4, _omitFieldNames ? '' : 'lang')
    ..aOS(5, _omitFieldNames ? '' : 'module')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  Setting clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  Setting copyWith(void Function(Setting) updates) =>
      super.copyWith((message) => updates(message as Setting)) as Setting;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use Setting() / Setting.new instead')
  static Setting create() => Setting._();
  static $pb.GeneratedMessage $_createMessage() => Setting._();
  @$core.override
  Setting createEmptyInstance() => Setting._();
  @$core.pragma('dart2js:noInline')
  static Setting getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<Setting>(Setting.$_createMessage);
  static Setting? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get object => $_getSZ(1);
  @$pb.TagNumber(2)
  set object($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasObject() => $_has(1);
  @$pb.TagNumber(2)
  void clearObject() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get objectId => $_getSZ(2);
  @$pb.TagNumber(3)
  set objectId($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasObjectId() => $_has(2);
  @$pb.TagNumber(3)
  void clearObjectId() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get lang => $_getSZ(3);
  @$pb.TagNumber(4)
  set lang($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasLang() => $_has(3);
  @$pb.TagNumber(4)
  void clearLang() => $_clearField(4);

  @$pb.TagNumber(5)
  $core.String get module => $_getSZ(4);
  @$pb.TagNumber(5)
  set module($core.String value) => $_setString(4, value);
  @$pb.TagNumber(5)
  $core.bool hasModule() => $_has(4);
  @$pb.TagNumber(5)
  void clearModule() => $_clearField(5);
}

/// SettingObject represents a stored setting with its value and metadata.
class SettingObject extends $pb.GeneratedMessage {
  factory SettingObject({
    $core.String? id,
    Setting? key,
    $core.String? value,
    $core.String? updated,
    $core.bool? secret,
    $core.String? fingerprint,
  }) {
    final result = SettingObject._();
    if (id != null) result.id = id;
    if (key != null) result.key = key;
    if (value != null) result.value = value;
    if (updated != null) result.updated = updated;
    if (secret != null) result.secret = secret;
    if (fingerprint != null) result.fingerprint = fingerprint;
    return result;
  }

  SettingObject._();

  factory SettingObject.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SettingObject()..mergeFromBuffer(data, registry);
  factory SettingObject.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SettingObject()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SettingObject',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: SettingObject.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOM<Setting>(2, _omitFieldNames ? '' : 'key',
        subBuilder: Setting.$_createMessage)
    ..aOS(3, _omitFieldNames ? '' : 'value')
    ..aOS(4, _omitFieldNames ? '' : 'updated')
    ..aOB(5, _omitFieldNames ? '' : 'secret')
    ..aOS(6, _omitFieldNames ? '' : 'fingerprint')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SettingObject clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SettingObject copyWith(void Function(SettingObject) updates) =>
      super.copyWith((message) => updates(message as SettingObject))
          as SettingObject;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SettingObject() / SettingObject.new instead')
  static SettingObject create() => SettingObject._();
  static $pb.GeneratedMessage $_createMessage() => SettingObject._();
  @$core.override
  SettingObject createEmptyInstance() => SettingObject._();
  @$core.pragma('dart2js:noInline')
  static SettingObject getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<SettingObject>(
          SettingObject.$_createMessage);
  static SettingObject? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  Setting get key => $_getN(1);
  @$pb.TagNumber(2)
  set key(Setting value) => $_setField(2, value);
  @$pb.TagNumber(2)
  $core.bool hasKey() => $_has(1);
  @$pb.TagNumber(2)
  void clearKey() => $_clearField(2);
  @$pb.TagNumber(2)
  Setting ensureKey() => $_ensure(1);

  @$pb.TagNumber(3)
  $core.String get value => $_getSZ(2);
  @$pb.TagNumber(3)
  set value($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasValue() => $_has(2);
  @$pb.TagNumber(3)
  void clearValue() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get updated => $_getSZ(3);
  @$pb.TagNumber(4)
  set updated($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasUpdated() => $_has(3);
  @$pb.TagNumber(4)
  void clearUpdated() => $_clearField(4);

  @$pb.TagNumber(5)
  $core.bool get secret => $_getBF(4);
  @$pb.TagNumber(5)
  set secret($core.bool value) => $_setBool(4, value);
  @$pb.TagNumber(5)
  $core.bool hasSecret() => $_has(4);
  @$pb.TagNumber(5)
  void clearSecret() => $_clearField(5);

  @$pb.TagNumber(6)
  $core.String get fingerprint => $_getSZ(5);
  @$pb.TagNumber(6)
  set fingerprint($core.String value) => $_setString(5, value);
  @$pb.TagNumber(6)
  $core.bool hasFingerprint() => $_has(5);
  @$pb.TagNumber(6)
  void clearFingerprint() => $_clearField(6);
}

/// GetRequest retrieves a single setting value.
class GetRequest extends $pb.GeneratedMessage {
  factory GetRequest({
    Setting? key,
  }) {
    final result = GetRequest._();
    if (key != null) result.key = key;
    return result;
  }

  GetRequest._();

  factory GetRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetRequest()..mergeFromBuffer(data, registry);
  factory GetRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: GetRequest.$_createMessage)
    ..aOM<Setting>(1, _omitFieldNames ? '' : 'key',
        subBuilder: Setting.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetRequest copyWith(void Function(GetRequest) updates) =>
      super.copyWith((message) => updates(message as GetRequest)) as GetRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use GetRequest() / GetRequest.new instead')
  static GetRequest create() => GetRequest._();
  static $pb.GeneratedMessage $_createMessage() => GetRequest._();
  @$core.override
  GetRequest createEmptyInstance() => GetRequest._();
  @$core.pragma('dart2js:noInline')
  static GetRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetRequest>(GetRequest.$_createMessage);
  static GetRequest? _defaultInstance;

  @$pb.TagNumber(1)
  Setting get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(Setting value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  Setting ensureKey() => $_ensure(0);
}

/// GetResponse returns the requested setting.
class GetResponse extends $pb.GeneratedMessage {
  factory GetResponse({
    SettingObject? data,
  }) {
    final result = GetResponse._();
    if (data != null) result.data = data;
    return result;
  }

  GetResponse._();

  factory GetResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetResponse()..mergeFromBuffer(data, registry);
  factory GetResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: GetResponse.$_createMessage)
    ..aOM<SettingObject>(1, _omitFieldNames ? '' : 'data',
        subBuilder: SettingObject.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetResponse copyWith(void Function(GetResponse) updates) =>
      super.copyWith((message) => updates(message as GetResponse))
          as GetResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use GetResponse() / GetResponse.new instead')
  static GetResponse create() => GetResponse._();
  static $pb.GeneratedMessage $_createMessage() => GetResponse._();
  @$core.override
  GetResponse createEmptyInstance() => GetResponse._();
  @$core.pragma('dart2js:noInline')
  static GetResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<GetResponse>(
          GetResponse.$_createMessage);
  static GetResponse? _defaultInstance;

  @$pb.TagNumber(1)
  SettingObject get data => $_getN(0);
  @$pb.TagNumber(1)
  set data(SettingObject value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasData() => $_has(0);
  @$pb.TagNumber(1)
  void clearData() => $_clearField(1);
  @$pb.TagNumber(1)
  SettingObject ensureData() => $_ensure(0);
}

/// SearchResponse returns settings matching search criteria.
class SearchResponse extends $pb.GeneratedMessage {
  factory SearchResponse({
    $core.Iterable<SettingObject>? data,
  }) {
    final result = SearchResponse._();
    if (data != null) result.data.addAll(data);
    return result;
  }

  SearchResponse._();

  factory SearchResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SearchResponse()..mergeFromBuffer(data, registry);
  factory SearchResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SearchResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SearchResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: SearchResponse.$_createMessage)
    ..pPM<SettingObject>(1, _omitFieldNames ? '' : 'data',
        subBuilder: SettingObject.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SearchResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SearchResponse copyWith(void Function(SearchResponse) updates) =>
      super.copyWith((message) => updates(message as SearchResponse))
          as SearchResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SearchResponse() / SearchResponse.new instead')
  static SearchResponse create() => SearchResponse._();
  static $pb.GeneratedMessage $_createMessage() => SearchResponse._();
  @$core.override
  SearchResponse createEmptyInstance() => SearchResponse._();
  @$core.pragma('dart2js:noInline')
  static SearchResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<SearchResponse>(
          SearchResponse.$_createMessage);
  static SearchResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<SettingObject> get data => $_getList(0);
}

/// ListRequest retrieves all settings matching a partial key.
class ListRequest extends $pb.GeneratedMessage {
  factory ListRequest({
    Setting? key,
  }) {
    final result = ListRequest._();
    if (key != null) result.key = key;
    return result;
  }

  ListRequest._();

  factory ListRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListRequest()..mergeFromBuffer(data, registry);
  factory ListRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: ListRequest.$_createMessage)
    ..aOM<Setting>(1, _omitFieldNames ? '' : 'key',
        subBuilder: Setting.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListRequest copyWith(void Function(ListRequest) updates) =>
      super.copyWith((message) => updates(message as ListRequest))
          as ListRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ListRequest() / ListRequest.new instead')
  static ListRequest create() => ListRequest._();
  static $pb.GeneratedMessage $_createMessage() => ListRequest._();
  @$core.override
  ListRequest createEmptyInstance() => ListRequest._();
  @$core.pragma('dart2js:noInline')
  static ListRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ListRequest>(
          ListRequest.$_createMessage);
  static ListRequest? _defaultInstance;

  @$pb.TagNumber(1)
  Setting get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(Setting value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  Setting ensureKey() => $_ensure(0);
}

/// ListResponse returns matching settings.
class ListResponse extends $pb.GeneratedMessage {
  factory ListResponse({
    $core.Iterable<SettingObject>? data,
  }) {
    final result = ListResponse._();
    if (data != null) result.data.addAll(data);
    return result;
  }

  ListResponse._();

  factory ListResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListResponse()..mergeFromBuffer(data, registry);
  factory ListResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: ListResponse.$_createMessage)
    ..pPM<SettingObject>(1, _omitFieldNames ? '' : 'data',
        subBuilder: SettingObject.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListResponse copyWith(void Function(ListResponse) updates) =>
      super.copyWith((message) => updates(message as ListResponse))
          as ListResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use ListResponse() / ListResponse.new instead')
  static ListResponse create() => ListResponse._();
  static $pb.GeneratedMessage $_createMessage() => ListResponse._();
  @$core.override
  ListResponse createEmptyInstance() => ListResponse._();
  @$core.pragma('dart2js:noInline')
  static ListResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<ListResponse>(
          ListResponse.$_createMessage);
  static ListResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<SettingObject> get data => $_getList(0);
}

/// SetRequest creates or updates a setting value.
class SetRequest extends $pb.GeneratedMessage {
  factory SetRequest({
    Setting? key,
    $core.String? value,
    $core.bool? secret,
  }) {
    final result = SetRequest._();
    if (key != null) result.key = key;
    if (value != null) result.value = value;
    if (secret != null) result.secret = secret;
    return result;
  }

  SetRequest._();

  factory SetRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SetRequest()..mergeFromBuffer(data, registry);
  factory SetRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SetRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SetRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: SetRequest.$_createMessage)
    ..aOM<Setting>(1, _omitFieldNames ? '' : 'key',
        subBuilder: Setting.$_createMessage)
    ..aOS(2, _omitFieldNames ? '' : 'value')
    ..aOB(3, _omitFieldNames ? '' : 'secret')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SetRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SetRequest copyWith(void Function(SetRequest) updates) =>
      super.copyWith((message) => updates(message as SetRequest)) as SetRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SetRequest() / SetRequest.new instead')
  static SetRequest create() => SetRequest._();
  static $pb.GeneratedMessage $_createMessage() => SetRequest._();
  @$core.override
  SetRequest createEmptyInstance() => SetRequest._();
  @$core.pragma('dart2js:noInline')
  static SetRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<SetRequest>(SetRequest.$_createMessage);
  static SetRequest? _defaultInstance;

  @$pb.TagNumber(1)
  Setting get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(Setting value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  Setting ensureKey() => $_ensure(0);

  @$pb.TagNumber(2)
  $core.String get value => $_getSZ(1);
  @$pb.TagNumber(2)
  set value($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasValue() => $_has(1);
  @$pb.TagNumber(2)
  void clearValue() => $_clearField(2);

  /// Store the value as a secret (requires setting_secret_manage). A setting
  /// that is already secret stays secret whatever this flag says, and
  /// replacing its value also requires setting_secret_manage. The service
  /// treats the credentials it knows as secret whatever this flag says.
  @$pb.TagNumber(3)
  $core.bool get secret => $_getBF(2);
  @$pb.TagNumber(3)
  set secret($core.bool value) => $_setBool(2, value);
  @$pb.TagNumber(3)
  $core.bool hasSecret() => $_has(2);
  @$pb.TagNumber(3)
  void clearSecret() => $_clearField(3);
}

/// SetResponse returns the updated setting.
class SetResponse extends $pb.GeneratedMessage {
  factory SetResponse({
    SettingObject? data,
  }) {
    final result = SetResponse._();
    if (data != null) result.data = data;
    return result;
  }

  SetResponse._();

  factory SetResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SetResponse()..mergeFromBuffer(data, registry);
  factory SetResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SetResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SetResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: SetResponse.$_createMessage)
    ..aOM<SettingObject>(1, _omitFieldNames ? '' : 'data',
        subBuilder: SettingObject.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SetResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SetResponse copyWith(void Function(SetResponse) updates) =>
      super.copyWith((message) => updates(message as SetResponse))
          as SetResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SetResponse() / SetResponse.new instead')
  static SetResponse create() => SetResponse._();
  static $pb.GeneratedMessage $_createMessage() => SetResponse._();
  @$core.override
  SetResponse createEmptyInstance() => SetResponse._();
  @$core.pragma('dart2js:noInline')
  static SetResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<SetResponse>(
          SetResponse.$_createMessage);
  static SetResponse? _defaultInstance;

  @$pb.TagNumber(1)
  SettingObject get data => $_getN(0);
  @$pb.TagNumber(1)
  set data(SettingObject value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasData() => $_has(0);
  @$pb.TagNumber(1)
  void clearData() => $_clearField(1);
  @$pb.TagNumber(1)
  SettingObject ensureData() => $_ensure(0);
}

/// DeleteRequest removes a setting and its value. The key is matched exactly:
/// every field, empty ones included, must equal the stored key.
class DeleteRequest extends $pb.GeneratedMessage {
  factory DeleteRequest({
    Setting? key,
  }) {
    final result = DeleteRequest._();
    if (key != null) result.key = key;
    return result;
  }

  DeleteRequest._();

  factory DeleteRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteRequest()..mergeFromBuffer(data, registry);
  factory DeleteRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'DeleteRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: DeleteRequest.$_createMessage)
    ..aOM<Setting>(1, _omitFieldNames ? '' : 'key',
        subBuilder: Setting.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteRequest copyWith(void Function(DeleteRequest) updates) =>
      super.copyWith((message) => updates(message as DeleteRequest))
          as DeleteRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use DeleteRequest() / DeleteRequest.new instead')
  static DeleteRequest create() => DeleteRequest._();
  static $pb.GeneratedMessage $_createMessage() => DeleteRequest._();
  @$core.override
  DeleteRequest createEmptyInstance() => DeleteRequest._();
  @$core.pragma('dart2js:noInline')
  static DeleteRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<DeleteRequest>(
          DeleteRequest.$_createMessage);
  static DeleteRequest? _defaultInstance;

  @$pb.TagNumber(1)
  Setting get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(Setting value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  Setting ensureKey() => $_ensure(0);
}

/// DeleteResponse returns the deleted setting's metadata (never a secret value).
class DeleteResponse extends $pb.GeneratedMessage {
  factory DeleteResponse({
    SettingObject? data,
  }) {
    final result = DeleteResponse._();
    if (data != null) result.data = data;
    return result;
  }

  DeleteResponse._();

  factory DeleteResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteResponse()..mergeFromBuffer(data, registry);
  factory DeleteResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'DeleteResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: DeleteResponse.$_createMessage)
    ..aOM<SettingObject>(1, _omitFieldNames ? '' : 'data',
        subBuilder: SettingObject.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteResponse copyWith(void Function(DeleteResponse) updates) =>
      super.copyWith((message) => updates(message as DeleteResponse))
          as DeleteResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use DeleteResponse() / DeleteResponse.new instead')
  static DeleteResponse create() => DeleteResponse._();
  static $pb.GeneratedMessage $_createMessage() => DeleteResponse._();
  @$core.override
  DeleteResponse createEmptyInstance() => DeleteResponse._();
  @$core.pragma('dart2js:noInline')
  static DeleteResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<DeleteResponse>(
          DeleteResponse.$_createMessage);
  static DeleteResponse? _defaultInstance;

  @$pb.TagNumber(1)
  SettingObject get data => $_getN(0);
  @$pb.TagNumber(1)
  set data(SettingObject value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasData() => $_has(0);
  @$pb.TagNumber(1)
  void clearData() => $_clearField(1);
  @$pb.TagNumber(1)
  SettingObject ensureData() => $_ensure(0);
}

/// ResolveSecretRequest asks for the plaintext of a setting, secret or not.
/// The key is matched exactly, with no wildcards: every field, empty ones
/// included, must equal the stored key.
class ResolveSecretRequest extends $pb.GeneratedMessage {
  factory ResolveSecretRequest({
    Setting? key,
  }) {
    final result = ResolveSecretRequest._();
    if (key != null) result.key = key;
    return result;
  }

  ResolveSecretRequest._();

  factory ResolveSecretRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ResolveSecretRequest()..mergeFromBuffer(data, registry);
  factory ResolveSecretRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ResolveSecretRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ResolveSecretRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: ResolveSecretRequest.$_createMessage)
    ..aOM<Setting>(1, _omitFieldNames ? '' : 'key',
        subBuilder: Setting.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ResolveSecretRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ResolveSecretRequest copyWith(void Function(ResolveSecretRequest) updates) =>
      super.copyWith((message) => updates(message as ResolveSecretRequest))
          as ResolveSecretRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ResolveSecretRequest() / ResolveSecretRequest.new instead')
  static ResolveSecretRequest create() => ResolveSecretRequest._();
  static $pb.GeneratedMessage $_createMessage() => ResolveSecretRequest._();
  @$core.override
  ResolveSecretRequest createEmptyInstance() => ResolveSecretRequest._();
  @$core.pragma('dart2js:noInline')
  static ResolveSecretRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ResolveSecretRequest>(
          ResolveSecretRequest.$_createMessage);
  static ResolveSecretRequest? _defaultInstance;

  @$pb.TagNumber(1)
  Setting get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(Setting value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  Setting ensureKey() => $_ensure(0);
}

/// ResolveSecretResponse carries the decrypted value.
class ResolveSecretResponse extends $pb.GeneratedMessage {
  factory ResolveSecretResponse({
    SettingObject? data,
  }) {
    final result = ResolveSecretResponse._();
    if (data != null) result.data = data;
    return result;
  }

  ResolveSecretResponse._();

  factory ResolveSecretResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ResolveSecretResponse()..mergeFromBuffer(data, registry);
  factory ResolveSecretResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ResolveSecretResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ResolveSecretResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'settings.v1'),
      createEmptyInstance: ResolveSecretResponse.$_createMessage)
    ..aOM<SettingObject>(1, _omitFieldNames ? '' : 'data',
        subBuilder: SettingObject.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ResolveSecretResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ResolveSecretResponse copyWith(
          void Function(ResolveSecretResponse) updates) =>
      super.copyWith((message) => updates(message as ResolveSecretResponse))
          as ResolveSecretResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ResolveSecretResponse() / ResolveSecretResponse.new instead')
  static ResolveSecretResponse create() => ResolveSecretResponse._();
  static $pb.GeneratedMessage $_createMessage() => ResolveSecretResponse._();
  @$core.override
  ResolveSecretResponse createEmptyInstance() => ResolveSecretResponse._();
  @$core.pragma('dart2js:noInline')
  static ResolveSecretResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ResolveSecretResponse>(
          ResolveSecretResponse.$_createMessage);
  static ResolveSecretResponse? _defaultInstance;

  @$pb.TagNumber(1)
  SettingObject get data => $_getN(0);
  @$pb.TagNumber(1)
  set data(SettingObject value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasData() => $_has(0);
  @$pb.TagNumber(1)
  void clearData() => $_clearField(1);
  @$pb.TagNumber(1)
  SettingObject ensureData() => $_ensure(0);
}

/// SettingsService provides hierarchical configuration management.
/// All RPCs require authentication via Bearer token.
class SettingsServiceApi {
  final $pb.RpcClient _client;

  SettingsServiceApi(this._client);

  /// Get retrieves a single setting value by its hierarchical key.
  /// Returns the most specific matching setting based on the key hierarchy.
  $async.Future<GetResponse> get($pb.ClientContext? ctx, GetRequest request) =>
      _client.invoke<GetResponse>(
          ctx, 'SettingsService', 'Get', request, GetResponse());

  /// List retrieves all settings matching a partial key.
  /// Empty fields in the key act as wildcards.
  $async.Future<ListResponse> list(
          $pb.ClientContext? ctx, ListRequest request) =>
      _client.invoke<ListResponse>(
          ctx, 'SettingsService', 'List', request, ListResponse());

  /// Search finds settings matching specified criteria.
  /// Supports full-text search and filtering. Secret values are never
  /// returned or matched.
  $async.Future<SearchResponse> search(
          $pb.ClientContext? ctx, $0.SearchRequest request) =>
      _client.invoke<SearchResponse>(
          ctx, 'SettingsService', 'Search', request, SearchResponse());

  /// Set creates or updates a setting value.
  /// Creates a new setting if it doesn't exist, updates if it does. Writing a
  /// secret or protected setting also requires setting_secret_manage.
  $async.Future<SetResponse> set($pb.ClientContext? ctx, SetRequest request) =>
      _client.invoke<SetResponse>(
          ctx, 'SettingsService', 'Set', request, SetResponse());

  /// Delete removes a setting and its value. Deleting a secret or protected
  /// setting also requires setting_secret_manage.
  $async.Future<DeleteResponse> delete(
          $pb.ClientContext? ctx, DeleteRequest request) =>
      _client.invoke<DeleteResponse>(
          ctx, 'SettingsService', 'Delete', request, DeleteResponse());

  /// ResolveSecret returns a setting's plaintext value, decrypting it when it
  /// is secret. It is the only RPC that returns a secret value, and is meant
  /// for the service account of the integration that consumes it: no role
  /// holds setting_secret_read, which is granted per service account. Every
  /// call is audited.
  $async.Future<ResolveSecretResponse> resolveSecret(
          $pb.ClientContext? ctx, ResolveSecretRequest request) =>
      _client.invoke<ResolveSecretResponse>(ctx, 'SettingsService',
          'ResolveSecret', request, ResolveSecretResponse());
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
