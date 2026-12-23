import 'dart:async';
import 'dart:math';
import 'dart:ui' as ui;

import 'package:antinvestor_api_files/antinvestor_api_files.dart' as files;
import 'package:fixnum/fixnum.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_cache_manager/flutter_cache_manager.dart';
import 'package:flutter_image_compress/flutter_image_compress.dart';

import 'profile_image_picker.dart';

/// Pictures anyone may see, such as profile and group photos: they open by
/// their link, without signing in.
class PublicImages {
  PublicImages({
    required Future<files.FilesServiceClient> Function() client,
    required this.filesUrl,
    this.prepare = withoutMetadata,
  }) : _client = client;

  final Future<files.FilesServiceClient> Function() _client;

  /// Address of the files service.
  final String filesUrl;

  /// Changes a picture before it goes up. By default this leaves out what the
  /// camera saved in the file, such as the place, since anyone can open it.
  final Future<PickedImage> Function(PickedImage image) prepare;

  static const _chunkSize = 256 * 1024;

  static String _base(String filesUrl) =>
      '${filesUrl.replaceAll(RegExp(r'/+$'), '')}/v1/public/media/';

  /// The media id of one of our own public pictures, or null for any other
  /// link.
  ///
  /// People save their own photo link. Loading one from another site would
  /// tell that site who looked.
  static String? mediaId(String filesUrl, String? url) {
    final base = _base(filesUrl);
    if (url == null || !url.startsWith(base)) return null;
    return RegExp(r'^[0-9A-Za-z][0-9A-Za-z_.:-]*/([0-9A-Za-z_-]+)$')
        .firstMatch(url.substring(base.length))
        ?.group(1);
  }

  /// Encodes [image] again, which leaves out everything but the picture.
  static Future<PickedImage> withoutMetadata(PickedImage image) async {
    // In a browser the image picker has already redrawn it.
    if (kIsWeb) return image;
    switch (defaultTargetPlatform) {
      case TargetPlatform.windows || TargetPlatform.linux:
        // The encoder below has no version for these.
        final codec = await ui.instantiateImageCodec(image.bytes);
        final frame = await codec.getNextFrame();
        final png = await frame.image.toByteData(
          format: ui.ImageByteFormat.png,
        );
        frame.image.dispose();
        codec.dispose();
        if (png == null) throw StateError('Could not encode the picture');
        return PickedImage(
          bytes: Uint8List.sublistView(png),
          fileName: image.fileName,
          mimeType: 'image/png',
        );
      case _:
        return PickedImage(
          bytes: await FlutterImageCompress.compressWithList(
            image.bytes,
            quality: 85,
          ),
          fileName: image.fileName,
        );
    }
  }

  /// Uploads [image] and returns its link.
  Future<String> upload(PickedImage image) async {
    final ready = await prepare(image);
    final client = await _client();
    final stored = await client.uploadContent(_requests(ready));
    // The server ignores the host part; other apps expect this one.
    final host = Uri.parse(filesUrl).host;
    return '${_base(filesUrl)}$host/${stored.mediaId}';
  }

  /// Copies [url] into the disk cache [CachedProfileAvatar] reads, so the
  /// photo also shows when the device is offline. Best effort.
  Future<void> warm(String? url) async {
    if (url == null || !url.startsWith('http')) return;
    try {
      await DefaultCacheManager().getSingleFile(url);
    } catch (_) {
      // Offline or a broken link: the avatar falls back to initials.
    }
  }

  /// Deletes the picture at [url], so its link stops working. Other links are
  /// ignored.
  Future<void> delete(String? url) async {
    final id = mediaId(filesUrl, url);
    if (id == null) return;
    final client = await _client();
    await client.deleteContent(files.DeleteContentRequest(mediaId: id));
  }

  Stream<files.UploadContentRequest> _requests(PickedImage image) async* {
    final bytes = image.bytes;
    yield files.UploadContentRequest(
      metadata: files.UploadMetadata(
        contentType: image.mimeType,
        filename: image.fileName,
        totalSize: Int64(bytes.length),
        visibility: files.MediaMetadata_Visibility.VISIBILITY_PUBLIC,
      ),
    );
    for (var at = 0; at < bytes.length; at += _chunkSize) {
      yield files.UploadContentRequest(
        chunk: Uint8List.sublistView(
          bytes,
          at,
          min(at + _chunkSize, bytes.length),
        ),
      );
    }
  }
}
