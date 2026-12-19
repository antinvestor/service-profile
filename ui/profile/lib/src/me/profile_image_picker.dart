import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:image_cropper/image_cropper.dart';
import 'package:image_picker/image_picker.dart';
import 'package:material_ui/material_ui.dart';

import 'cached_profile_avatar.dart';

/// A photo the person picked, ready to upload.
class PickedImage {
  const PickedImage({
    required this.bytes,
    required this.fileName,
    this.mimeType = 'image/jpeg',
  });

  final Uint8List bytes;
  final String fileName;
  final String mimeType;
}

/// Shows a photo that can be tapped to take or choose another one, cropped to
/// a square.
///
/// The phone's own picker and cropper shrink the photo to [maxSize], so the
/// app never holds the full camera image in memory.
class ProfileImagePicker extends StatefulWidget {
  const ProfileImagePicker({
    required this.onImagePicked,
    super.key,
    this.size = 144,
    this.name,
    this.currentImageUrl,
    this.selectedImage,
    this.enabled = true,
    this.label = 'Change profile photo',
    this.maxSize = 512,
    this.recoverLostPhoto = false,
    this.picker,
    this.crop,
  });

  final void Function(PickedImage image) onImagePicked;
  final double size;

  /// Shown as initials while there is no photo.
  final String? name;
  final String? currentImageUrl;

  /// The photo last passed to [onImagePicked], shown until it is saved.
  final PickedImage? selectedImage;
  final bool enabled;

  /// What a screen reader says.
  final String label;

  /// Longest side in pixels.
  final int maxSize;

  /// Android may close the app while the camera is open. With this the photo
  /// is picked up the next time the widget is shown. Leave it off if the app
  /// also uses `image_picker` elsewhere: the lost image may be from there.
  final bool recoverLostPhoto;

  /// Replace the platform's picker and cropper in tests.
  @visibleForTesting
  final ImagePicker? picker;
  @visibleForTesting
  final Future<Uint8List?> Function(String path)? crop;

  @override
  State<ProfileImagePicker> createState() => _ProfileImagePickerState();
}

class _ProfileImagePickerState extends State<ProfileImagePicker> {
  late final ImagePicker _imagePicker = widget.picker ?? ImagePicker();

  @override
  void initState() {
    super.initState();
    if (widget.recoverLostPhoto &&
        !kIsWeb &&
        defaultTargetPlatform == TargetPlatform.android) {
      unawaited(_recover());
    }
  }

  Future<void> _recover() async {
    try {
      final file = (await _imagePicker.retrieveLostData()).file;
      if (file != null) await _use(file);
    } catch (e) {
      debugPrint('Could not recover a photo: $e');
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final selected = widget.selectedImage;
    return Semantics(
      button: true,
      enabled: widget.enabled,
      label: widget.label,
      child: GestureDetector(
        onTap: widget.enabled ? _showImageSourceDialog : null,
        child: Stack(
          children: [
            if (selected != null)
              CircleAvatar(
                radius: widget.size / 2,
                backgroundColor: colors.primaryContainer,
                backgroundImage: MemoryImage(selected.bytes),
              )
            else
              CachedProfileAvatar(
                imageUrl: widget.currentImageUrl,
                name: widget.name,
                radius: widget.size / 2,
              ),
            if (widget.enabled)
              Positioned(
                bottom: 0,
                right: 0,
                child: Container(
                  width: widget.size * 0.28,
                  height: widget.size * 0.28,
                  decoration: BoxDecoration(
                    color: colors.primary,
                    shape: BoxShape.circle,
                    border: Border.all(color: colors.surface, width: 3),
                  ),
                  child: Icon(
                    Icons.camera_alt,
                    color: colors.onPrimary,
                    size: widget.size * 0.14,
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  void _showImageSourceDialog() {
    showModalBottomSheet<void>(
      context: context,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.photo_library_outlined),
              title: const Text('Choose from gallery'),
              onTap: () {
                Navigator.pop(context);
                _pickImage(ImageSource.gallery);
              },
            ),
            ListTile(
              leading: const Icon(Icons.camera_alt_outlined),
              title: const Text('Take a photo'),
              onTap: () {
                Navigator.pop(context);
                _pickImage(ImageSource.camera);
              },
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _pickImage(ImageSource source) async {
    try {
      // Larger than needed, so there is room to crop.
      final file = await _imagePicker.pickImage(
        source: source,
        maxWidth: widget.maxSize * 2.0,
        maxHeight: widget.maxSize * 2.0,
        imageQuality: 85,
      );
      if (file != null) await _use(file);
    } catch (e) {
      debugPrint('Could not use the photo: $e');
      if (!mounted) return;
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(
        const SnackBar(
          content: Text('Could not open the photo. Please try another one.'),
        ),
      );
    }
  }

  Future<void> _use(XFile file) async {
    final bytes = await (widget.crop ?? _cropImage)(file.path);
    if (bytes == null || !mounted) return;
    widget.onImagePicked(
      PickedImage(
        bytes: bytes,
        fileName: file.name,
        mimeType: _mimeType(bytes),
      ),
    );
  }

  Future<Uint8List?> _cropImage(String path) async {
    // The cropper has no desktop version; on the web it needs extra setup.
    if (kIsWeb ||
        defaultTargetPlatform != TargetPlatform.android &&
            defaultTargetPlatform != TargetPlatform.iOS) {
      return XFile(path).readAsBytes();
    }
    final theme = Theme.of(context);
    final cropped = await ImageCropper().cropImage(
      sourcePath: path,
      maxWidth: widget.maxSize,
      maxHeight: widget.maxSize,
      compressQuality: 85,
      aspectRatio: const CropAspectRatio(ratioX: 1, ratioY: 1),
      uiSettings: cropSettings(theme),
    );
    return cropped?.readAsBytes();
  }

  static String _mimeType(Uint8List bytes) => switch (bytes) {
    [0x89, 0x50, 0x4E, 0x47, ...] => 'image/png',
    [0x47, 0x49, 0x46, ...] => 'image/gif',
    [0x52, 0x49, 0x46, 0x46, _, _, _, _, 0x57, 0x45, 0x42, 0x50, ...] =>
      'image/webp',
    _ => 'image/jpeg',
  };
}

/// The platform's crop screen in the colours of the app, light or dark.
@visibleForTesting
List<PlatformUiSettings> cropSettings(ThemeData theme) {
  final colors = theme.colorScheme;
  final bar = theme.appBarTheme.backgroundColor ?? colors.surface;
  bool isLight(Color color) =>
      ThemeData.estimateBrightnessForColor(color) == Brightness.light;
  return [
    AndroidUiSettings(
      toolbarTitle: 'Crop photo',
      toolbarColor: bar,
      toolbarWidgetColor:
          theme.appBarTheme.foregroundColor ??
          (theme.appBarTheme.backgroundColor == null
              ? colors.onSurface
              : isLight(bar)
              ? Colors.black
              : Colors.white),
      statusBarLight: isLight(bar),
      navBarLight: isLight(colors.surface),
      backgroundColor: colors.surface,
      activeControlsWidgetColor: colors.primary,
      dimmedLayerColor: colors.surface.withValues(alpha: 0.7),
      cropFrameColor: colors.primary,
      cropGridColor: colors.onSurface.withValues(alpha: 0.4),
      hideBottomControls: true,
      lockAspectRatio: true,
      initAspectRatio: CropAspectRatioPreset.square,
    ),
    IOSUiSettings(
      title: 'Crop photo',
      aspectRatioLockEnabled: true,
      aspectRatioPickerButtonHidden: true,
      resetAspectRatioEnabled: false,
    ),
  ];
}
