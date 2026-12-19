import 'package:material_ui/material_ui.dart';

import 'profile_image_picker.dart';

/// [ProfileImagePicker] with a hint and, when there is a photo, a way to
/// remove it.
class ProfilePhotoSection extends StatelessWidget {
  const ProfilePhotoSection({
    required this.onImagePicked,
    required this.onRemove,
    super.key,
    this.name,
    this.currentImageUrl,
    this.selectedImage,
    this.size = 120,
    this.recoverLostPhoto = false,
  });

  final void Function(PickedImage image) onImagePicked;

  /// Called once the person has confirmed.
  final VoidCallback onRemove;
  final String? name;
  final String? currentImageUrl;

  /// A picked photo that is not saved yet.
  final PickedImage? selectedImage;
  final double size;
  final bool recoverLostPhoto;

  Future<void> _confirmRemove(BuildContext context) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Remove Photo'),
        content: const Text(
          'Are you sure you want to remove your profile photo?',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Cancel'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(context, true),
            style: TextButton.styleFrom(
              foregroundColor: Theme.of(context).colorScheme.error,
            ),
            child: const Text('Remove'),
          ),
        ],
      ),
    );
    if (confirmed ?? false) onRemove();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final hasPhoto =
        selectedImage != null || (currentImageUrl?.isNotEmpty ?? false);
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        ProfileImagePicker(
          onImagePicked: onImagePicked,
          name: name,
          currentImageUrl: currentImageUrl,
          selectedImage: selectedImage,
          size: size,
          recoverLostPhoto: recoverLostPhoto,
        ),
        const SizedBox(height: 8),
        Text(
          hasPhoto ? 'Tap to change photo' : 'Tap to add a photo',
          style: theme.textTheme.bodySmall?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        if (hasPhoto)
          TextButton(
            onPressed: () => _confirmRemove(context),
            style: TextButton.styleFrom(
              foregroundColor: theme.colorScheme.error,
            ),
            child: const Text('Remove photo'),
          ),
      ],
    );
  }
}
