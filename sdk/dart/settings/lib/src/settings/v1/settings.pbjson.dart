// This is a generated file - do not edit.
//
// Generated from settings/v1/settings.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports
// ignore_for_file: unused_import

import 'dart:convert' as $convert;
import 'dart:core' as $core;
import 'dart:typed_data' as $typed_data;

import 'package:protobuf/well_known_types/google/protobuf/struct.pbjson.dart'
    as $1;

import '../../common/v1/common.pbjson.dart' as $0;

@$core.Deprecated('Use settingDescriptor instead')
const Setting$json = {
  '1': 'Setting',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'name'},
    {'1': 'object', '3': 2, '4': 1, '5': 9, '8': {}, '10': 'object'},
    {'1': 'object_id', '3': 3, '4': 1, '5': 9, '8': {}, '10': 'objectId'},
    {'1': 'lang', '3': 4, '4': 1, '5': 9, '8': {}, '10': 'lang'},
    {'1': 'module', '3': 5, '4': 1, '5': 9, '8': {}, '10': 'module'},
  ],
};

/// Descriptor for `Setting`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List settingDescriptor = $convert.base64Decode(
    'CgdTZXR0aW5nEh4KBG5hbWUYASABKAlCCrpIB9gBAXICEAJSBG5hbWUSIgoGb2JqZWN0GAIgAS'
    'gJQgq6SAfYAQFyAhACUgZvYmplY3QSOwoJb2JqZWN0X2lkGAMgASgJQh66SBvYAQFyFhADGCgy'
    'EFswLTlhLXpfLV17Myw0MH1SCG9iamVjdElkEh4KBGxhbmcYBCABKAlCCrpIB9gBAXICEAJSBG'
    'xhbmcSIgoGbW9kdWxlGAUgASgJQgq6SAfYAQFyAhADUgZtb2R1bGU=');

@$core.Deprecated('Use settingObjectDescriptor instead')
const SettingObject$json = {
  '1': 'SettingObject',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
    {
      '1': 'key',
      '3': 2,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.Setting',
      '10': 'key'
    },
    {'1': 'value', '3': 3, '4': 1, '5': 9, '10': 'value'},
    {'1': 'updated', '3': 4, '4': 1, '5': 9, '10': 'updated'},
    {'1': 'secret', '3': 5, '4': 1, '5': 8, '10': 'secret'},
    {'1': 'fingerprint', '3': 6, '4': 1, '5': 9, '10': 'fingerprint'},
  ],
};

/// Descriptor for `SettingObject`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List settingObjectDescriptor = $convert.base64Decode(
    'Cg1TZXR0aW5nT2JqZWN0EisKAmlkGAEgASgJQhu6SBhyFhADGCgyEFswLTlhLXpfLV17Myw0MH'
    '1SAmlkEiYKA2tleRgCIAEoCzIULnNldHRpbmdzLnYxLlNldHRpbmdSA2tleRIUCgV2YWx1ZRgD'
    'IAEoCVIFdmFsdWUSGAoHdXBkYXRlZBgEIAEoCVIHdXBkYXRlZBIWCgZzZWNyZXQYBSABKAhSBn'
    'NlY3JldBIgCgtmaW5nZXJwcmludBgGIAEoCVILZmluZ2VycHJpbnQ=');

@$core.Deprecated('Use getRequestDescriptor instead')
const GetRequest$json = {
  '1': 'GetRequest',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.Setting',
      '10': 'key'
    },
  ],
};

/// Descriptor for `GetRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getRequestDescriptor = $convert.base64Decode(
    'CgpHZXRSZXF1ZXN0EiYKA2tleRgBIAEoCzIULnNldHRpbmdzLnYxLlNldHRpbmdSA2tleQ==');

@$core.Deprecated('Use getResponseDescriptor instead')
const GetResponse$json = {
  '1': 'GetResponse',
  '2': [
    {
      '1': 'data',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.SettingObject',
      '10': 'data'
    },
  ],
};

/// Descriptor for `GetResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getResponseDescriptor = $convert.base64Decode(
    'CgtHZXRSZXNwb25zZRIuCgRkYXRhGAEgASgLMhouc2V0dGluZ3MudjEuU2V0dGluZ09iamVjdF'
    'IEZGF0YQ==');

@$core.Deprecated('Use searchResponseDescriptor instead')
const SearchResponse$json = {
  '1': 'SearchResponse',
  '2': [
    {
      '1': 'data',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.settings.v1.SettingObject',
      '10': 'data'
    },
  ],
};

/// Descriptor for `SearchResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List searchResponseDescriptor = $convert.base64Decode(
    'Cg5TZWFyY2hSZXNwb25zZRIuCgRkYXRhGAEgAygLMhouc2V0dGluZ3MudjEuU2V0dGluZ09iam'
    'VjdFIEZGF0YQ==');

@$core.Deprecated('Use listRequestDescriptor instead')
const ListRequest$json = {
  '1': 'ListRequest',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.Setting',
      '10': 'key'
    },
  ],
};

/// Descriptor for `ListRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listRequestDescriptor = $convert.base64Decode(
    'CgtMaXN0UmVxdWVzdBImCgNrZXkYASABKAsyFC5zZXR0aW5ncy52MS5TZXR0aW5nUgNrZXk=');

@$core.Deprecated('Use listResponseDescriptor instead')
const ListResponse$json = {
  '1': 'ListResponse',
  '2': [
    {
      '1': 'data',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.settings.v1.SettingObject',
      '10': 'data'
    },
  ],
};

/// Descriptor for `ListResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listResponseDescriptor = $convert.base64Decode(
    'CgxMaXN0UmVzcG9uc2USLgoEZGF0YRgBIAMoCzIaLnNldHRpbmdzLnYxLlNldHRpbmdPYmplY3'
    'RSBGRhdGE=');

@$core.Deprecated('Use setRequestDescriptor instead')
const SetRequest$json = {
  '1': 'SetRequest',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.Setting',
      '10': 'key'
    },
    {'1': 'value', '3': 2, '4': 1, '5': 9, '10': 'value'},
    {'1': 'secret', '3': 3, '4': 1, '5': 8, '10': 'secret'},
  ],
};

/// Descriptor for `SetRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List setRequestDescriptor = $convert.base64Decode(
    'CgpTZXRSZXF1ZXN0EiYKA2tleRgBIAEoCzIULnNldHRpbmdzLnYxLlNldHRpbmdSA2tleRIUCg'
    'V2YWx1ZRgCIAEoCVIFdmFsdWUSFgoGc2VjcmV0GAMgASgIUgZzZWNyZXQ=');

@$core.Deprecated('Use setResponseDescriptor instead')
const SetResponse$json = {
  '1': 'SetResponse',
  '2': [
    {
      '1': 'data',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.SettingObject',
      '10': 'data'
    },
  ],
};

/// Descriptor for `SetResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List setResponseDescriptor = $convert.base64Decode(
    'CgtTZXRSZXNwb25zZRIuCgRkYXRhGAEgASgLMhouc2V0dGluZ3MudjEuU2V0dGluZ09iamVjdF'
    'IEZGF0YQ==');

@$core.Deprecated('Use deleteRequestDescriptor instead')
const DeleteRequest$json = {
  '1': 'DeleteRequest',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.Setting',
      '8': {},
      '10': 'key'
    },
  ],
};

/// Descriptor for `DeleteRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List deleteRequestDescriptor = $convert.base64Decode(
    'Cg1EZWxldGVSZXF1ZXN0Ei4KA2tleRgBIAEoCzIULnNldHRpbmdzLnYxLlNldHRpbmdCBrpIA8'
    'gBAVIDa2V5');

@$core.Deprecated('Use deleteResponseDescriptor instead')
const DeleteResponse$json = {
  '1': 'DeleteResponse',
  '2': [
    {
      '1': 'data',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.SettingObject',
      '10': 'data'
    },
  ],
};

/// Descriptor for `DeleteResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List deleteResponseDescriptor = $convert.base64Decode(
    'Cg5EZWxldGVSZXNwb25zZRIuCgRkYXRhGAEgASgLMhouc2V0dGluZ3MudjEuU2V0dGluZ09iam'
    'VjdFIEZGF0YQ==');

@$core.Deprecated('Use resolveSecretRequestDescriptor instead')
const ResolveSecretRequest$json = {
  '1': 'ResolveSecretRequest',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.Setting',
      '8': {},
      '10': 'key'
    },
  ],
};

/// Descriptor for `ResolveSecretRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List resolveSecretRequestDescriptor = $convert.base64Decode(
    'ChRSZXNvbHZlU2VjcmV0UmVxdWVzdBIuCgNrZXkYASABKAsyFC5zZXR0aW5ncy52MS5TZXR0aW'
    '5nQga6SAPIAQFSA2tleQ==');

@$core.Deprecated('Use resolveSecretResponseDescriptor instead')
const ResolveSecretResponse$json = {
  '1': 'ResolveSecretResponse',
  '2': [
    {
      '1': 'data',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.settings.v1.SettingObject',
      '10': 'data'
    },
  ],
};

/// Descriptor for `ResolveSecretResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List resolveSecretResponseDescriptor = $convert.base64Decode(
    'ChVSZXNvbHZlU2VjcmV0UmVzcG9uc2USLgoEZGF0YRgBIAEoCzIaLnNldHRpbmdzLnYxLlNldH'
    'RpbmdPYmplY3RSBGRhdGE=');

const $core.Map<$core.String, $core.dynamic> SettingsServiceBase$json = {
  '1': 'SettingsService',
  '2': [
    {
      '1': 'Get',
      '2': '.settings.v1.GetRequest',
      '3': '.settings.v1.GetResponse',
      '4': {'34': 1},
    },
    {
      '1': 'List',
      '2': '.settings.v1.ListRequest',
      '3': '.settings.v1.ListResponse',
      '4': {'34': 1},
      '6': true,
    },
    {
      '1': 'Search',
      '2': '.common.v1.SearchRequest',
      '3': '.settings.v1.SearchResponse',
      '4': {'34': 1},
      '6': true,
    },
    {
      '1': 'Set',
      '2': '.settings.v1.SetRequest',
      '3': '.settings.v1.SetResponse',
      '4': {}
    },
    {
      '1': 'Delete',
      '2': '.settings.v1.DeleteRequest',
      '3': '.settings.v1.DeleteResponse',
      '4': {'34': 2},
    },
    {
      '1': 'ResolveSecret',
      '2': '.settings.v1.ResolveSecretRequest',
      '3': '.settings.v1.ResolveSecretResponse',
      '4': {'34': 1},
    },
  ],
  '3': {},
};

@$core.Deprecated('Use settingsServiceDescriptor instead')
const $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
    SettingsServiceBase$messageJson = {
  '.settings.v1.GetRequest': GetRequest$json,
  '.settings.v1.Setting': Setting$json,
  '.settings.v1.GetResponse': GetResponse$json,
  '.settings.v1.SettingObject': SettingObject$json,
  '.settings.v1.ListRequest': ListRequest$json,
  '.settings.v1.ListResponse': ListResponse$json,
  '.common.v1.SearchRequest': $0.SearchRequest$json,
  '.common.v1.PageCursor': $0.PageCursor$json,
  '.google.protobuf.Struct': $1.Struct$json,
  '.google.protobuf.Struct.FieldsEntry': $1.Struct_FieldsEntry$json,
  '.google.protobuf.Value': $1.Value$json,
  '.google.protobuf.ListValue': $1.ListValue$json,
  '.settings.v1.SearchResponse': SearchResponse$json,
  '.settings.v1.SetRequest': SetRequest$json,
  '.settings.v1.SetResponse': SetResponse$json,
  '.settings.v1.DeleteRequest': DeleteRequest$json,
  '.settings.v1.DeleteResponse': DeleteResponse$json,
  '.settings.v1.ResolveSecretRequest': ResolveSecretRequest$json,
  '.settings.v1.ResolveSecretResponse': ResolveSecretResponse$json,
};

/// Descriptor for `SettingsService`. Decode as a `google.protobuf.ServiceDescriptorProto`.
final $typed_data.Uint8List settingsServiceDescriptor = $convert.base64Decode(
    'Cg9TZXR0aW5nc1NlcnZpY2UStwIKA0dldBIXLnNldHRpbmdzLnYxLkdldFJlcXVlc3QaGC5zZX'
    'R0aW5ncy52MS5HZXRSZXNwb25zZSL8AZACAbpH4wEKCFNldHRpbmdzEhNHZXQgYSBzZXR0aW5n'
    'IHZhbHVlGrUBUmV0cmlldmVzIGEgc2luZ2xlIHNldHRpbmcgdmFsdWUgYnkgaXRzIGhpZXJhcm'
    'NoaWNhbCBrZXkuIFRoZSBzZXJ2aWNlIHJldHVybnMgdGhlIG1vc3Qgc3BlY2lmaWMgbWF0Y2hp'
    'bmcgc2V0dGluZyBiYXNlZCBvbiB0aGUga2V5IGhpZXJhcmNoeSAoaW5zdGFuY2UtbGV2ZWwgPi'
    'BvYmplY3QtbGV2ZWwgPiBnbG9iYWwpLioKZ2V0U2V0dGluZ4K1GA4KDHNldHRpbmdfdmlldxLJ'
    'AgoETGlzdBIYLnNldHRpbmdzLnYxLkxpc3RSZXF1ZXN0Ghkuc2V0dGluZ3MudjEuTGlzdFJlc3'
    'BvbnNlIokCkAIBukfwAQoIU2V0dGluZ3MSHExpc3Qgc2V0dGluZ3MgYnkgcGFydGlhbCBrZXka'
    'twFSZXRyaWV2ZXMgYWxsIHNldHRpbmdzIG1hdGNoaW5nIGEgcGFydGlhbCBrZXkuIEVtcHR5IG'
    'ZpZWxkcyBpbiB0aGUga2V5IGFjdCBhcyB3aWxkY2FyZHMsIGFsbG93aW5nIGZsZXhpYmxlIHF1'
    'ZXJpZXMgKGUuZy4sIGFsbCBzZXR0aW5ncyBmb3IgYW4gb2JqZWN0IHR5cGUsIGFsbCBzZXR0aW'
    '5ncyBpbiBhIGxhbmd1YWdlKS4qDGxpc3RTZXR0aW5nc4K1GA4KDHNldHRpbmdfdmlldzABEpkC'
    'CgZTZWFyY2gSGC5jb21tb24udjEuU2VhcmNoUmVxdWVzdBobLnNldHRpbmdzLnYxLlNlYXJjaF'
    'Jlc3BvbnNlItUBkAIBuke8AQoIU2V0dGluZ3MSD1NlYXJjaCBzZXR0aW5ncxqOAVNlYXJjaGVz'
    'IGZvciBzZXR0aW5ncyBtYXRjaGluZyBzcGVjaWZpZWQgY3JpdGVyaWEgaW5jbHVkaW5nIGZ1bG'
    'wtdGV4dCBzZWFyY2ggb24gbmFtZXMgYW5kIHZhbHVlcywgZGF0ZSByYW5nZSBmaWx0ZXJpbmcs'
    'IGFuZCBjdXN0b20gcHJvcGVydGllcy4qDnNlYXJjaFNldHRpbmdzgrUYDgoMc2V0dGluZ192aW'
    'V3MAESlAMKA1NldBIXLnNldHRpbmdzLnYxLlNldFJlcXVlc3QaGC5zZXR0aW5ncy52MS5TZXRS'
    'ZXNwb25zZSLZArpHwQIKCFNldHRpbmdzEhpDcmVhdGUgb3IgdXBkYXRlIGEgc2V0dGluZxqMAk'
    'NyZWF0ZXMgb3IgdXBkYXRlcyBhIHNldHRpbmcgdmFsdWUuIElmIHRoZSBzZXR0aW5nIGV4aXN0'
    'cywgaXQgaXMgdXBkYXRlZCB3aXRoIHRoZSBuZXcgdmFsdWUgYW5kIHRpbWVzdGFtcC4gSWYgaX'
    'QgZG9lc24ndCBleGlzdCwgYSBuZXcgc2V0dGluZyBpcyBjcmVhdGVkLiBXcml0aW5nIGEgc2Vj'
    'cmV0IG9yIHByb3RlY3RlZCBzZXR0aW5nIChzdWNoIGFzIGEgcGFydGl0aW9uJ3MgcGF5bWVudC'
    'BtZXRob2RzKSBhbHNvIHJlcXVpcmVzIHNldHRpbmdfc2VjcmV0X21hbmFnZS4qCnNldFNldHRp'
    'bmeCtRgQCg5zZXR0aW5nX21hbmFnZRKhAgoGRGVsZXRlEhouc2V0dGluZ3MudjEuRGVsZXRlUm'
    'VxdWVzdBobLnNldHRpbmdzLnYxLkRlbGV0ZVJlc3BvbnNlIt0BkAICukfCAQoIU2V0dGluZ3MS'
    'EERlbGV0ZSBhIHNldHRpbmcalAFSZW1vdmVzIGEgc2V0dGluZyBhbmQgaXRzIHZhbHVlLiBEZW'
    'xldGluZyBhIHNlY3JldCBvciBwcm90ZWN0ZWQgc2V0dGluZyAoc3VjaCBhcyBhIHBhcnRpdGlv'
    'bidzIHBheW1lbnQgbWV0aG9kcykgYWxzbyByZXF1aXJlcyBzZXR0aW5nX3NlY3JldF9tYW5hZ2'
    'UuKg1kZWxldGVTZXR0aW5ngrUYEAoOc2V0dGluZ19tYW5hZ2US/wIKDVJlc29sdmVTZWNyZXQS'
    'IS5zZXR0aW5ncy52MS5SZXNvbHZlU2VjcmV0UmVxdWVzdBoiLnNldHRpbmdzLnYxLlJlc29sdm'
    'VTZWNyZXRSZXNwb25zZSKmApACAbpHhgIKCFNldHRpbmdzEiNSZXNvbHZlIGEgc2V0dGluZydz'
    'IHBsYWludGV4dCB2YWx1ZRrFAVJldHVybnMgYSBzZXR0aW5nJ3MgdmFsdWUsIGRlY3J5cHRpbm'
    'cgaXQgd2hlbiBpdCBpcyBzZWNyZXQuIFNlcnZpY2UtdG8tc2VydmljZSBvbmx5OiBzZXR0aW5n'
    'X3NlY3JldF9yZWFkIGlzIGdyYW50ZWQgZXhwbGljaXRseSB0byB0aGUgY29uc3VtaW5nIGludG'
    'VncmF0aW9uJ3Mgc2VydmljZSBhY2NvdW50LiBFdmVyeSBjYWxsIGlzIGF1ZGl0ZWQuKg1yZXNv'
    'bHZlU2VjcmV0grUYFQoTc2V0dGluZ19zZWNyZXRfcmVhZBq6AoK1GLUCCg9zZXJ2aWNlX3NldH'
    'RpbmcSDHNldHRpbmdfdmlldxIOc2V0dGluZ19tYW5hZ2USFXNldHRpbmdfc2VjcmV0X21hbmFn'
    'ZRITc2V0dGluZ19zZWNyZXRfcmVhZBo3CAESDHNldHRpbmdfdmlldxIOc2V0dGluZ19tYW5hZ2'
    'USFXNldHRpbmdfc2VjcmV0X21hbmFnZRo3CAISDHNldHRpbmdfdmlldxIOc2V0dGluZ19tYW5h'
    'Z2USFXNldHRpbmdfc2VjcmV0X21hbmFnZRoQCAMSDHNldHRpbmdfdmlldxoQCAQSDHNldHRpbm'
    'dfdmlldxogCAUSDHNldHRpbmdfdmlldxIOc2V0dGluZ19tYW5hZ2UaIAgGEgxzZXR0aW5nX3Zp'
    'ZXcSDnNldHRpbmdfbWFuYWdl');
