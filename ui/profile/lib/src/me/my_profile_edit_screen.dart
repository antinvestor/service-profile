import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import 'my_profile_repository.dart';
import 'profile_errors.dart';
import 'profile_image_picker.dart';
import 'profile_photo_section.dart';

/// Edits the signed-in person's photo and name, and whatever the app adds.
class MyProfileEditScreen extends ConsumerStatefulWidget {
  const MyProfileEditScreen({
    required this.onDone,
    super.key,
    this.photoNote,
    this.extraSections = const [],
    this.onSaveExtras,
    this.recoverLostPhoto = false,
  });

  /// Leaves the screen: called by the back button and once all is saved.
  final VoidCallback onDone;

  /// A line under the photo, such as who can see it.
  final String? photoNote;

  /// The app's own fields, shown below the name.
  final List<Widget> extraSections;

  /// Saves the app's own fields. Throw to keep the screen open.
  final Future<void> Function()? onSaveExtras;

  /// See [ProfileImagePicker.recoverLostPhoto].
  final bool recoverLostPhoto;

  @override
  ConsumerState<MyProfileEditScreen> createState() =>
      _MyProfileEditScreenState();
}

class _MyProfileEditScreenState extends ConsumerState<MyProfileEditScreen> {
  final _nameController = TextEditingController();
  PickedImage? _selectedImage;
  String? _currentPhotoUrl;
  bool _removePhoto = false;
  bool _isLoading = true;
  bool _isSaving = false;

  @override
  void initState() {
    super.initState();
    _loadProfile();
  }

  @override
  void dispose() {
    _nameController.dispose();
    super.dispose();
  }

  Future<void> _loadProfile() async {
    try {
      final profile = await ref.read(myProfileRepositoryProvider).load();
      _nameController.text = profile?.name ?? '';
      _currentPhotoUrl = profile?.photoUrl;
    } catch (e) {
      debugPrint('Could not load the profile: $e');
      if (mounted) _show('Failed to load profile. Please try again.');
    } finally {
      if (mounted) setState(() => _isLoading = false);
    }
  }

  void _show(String message) =>
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(message)));

  Future<void> _save() async {
    if (_isSaving) return;
    setState(() => _isSaving = true);
    try {
      await ref
          .read(myProfileRepositoryProvider)
          .save(
            name: _nameController.text,
            photo: _selectedImage,
            removePhoto: _removePhoto,
          );
      ref.invalidate(myProfileProvider);
      await widget.onSaveExtras?.call();
      if (!mounted) return;
      _show('Profile updated successfully');
      widget.onDone();
    } catch (e) {
      debugPrint('Could not save the profile: $e');
      if (mounted) {
        _show('Could not save your profile: ${profileErrorText(e)}');
      }
    } finally {
      if (mounted) setState(() => _isSaving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final note = widget.photoNote;
    return Scaffold(
      appBar: AppBar(
        leading: BackButton(onPressed: widget.onDone),
        title: const Text('Edit Profile'),
        actions: [
          if (_isSaving)
            const Padding(
              padding: EdgeInsets.all(16),
              child: SizedBox.square(
                dimension: 20,
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
            )
          else
            TextButton(
              onPressed: _isLoading ? null : _save,
              child: Text(
                'Save',
                style: TextStyle(
                  // The app bar may have its own colour.
                  color: theme.appBarTheme.foregroundColor,
                  fontWeight: FontWeight.bold,
                ),
              ),
            ),
        ],
      ),
      body: _isLoading
          ? const Center(child: CircularProgressIndicator())
          : SingleChildScrollView(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Center(
                    child: ProfilePhotoSection(
                      name: _nameController.text,
                      currentImageUrl: _currentPhotoUrl,
                      selectedImage: _selectedImage,
                      recoverLostPhoto: widget.recoverLostPhoto,
                      onImagePicked: (image) => setState(() {
                        _selectedImage = image;
                        _removePhoto = false;
                      }),
                      onRemove: () => setState(() {
                        _selectedImage = null;
                        _currentPhotoUrl = null;
                        _removePhoto = true;
                      }),
                    ),
                  ),
                  if (note != null)
                    Padding(
                      padding: const EdgeInsets.only(top: 4),
                      child: Text(
                        note,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                      ),
                    ),
                  const SizedBox(height: 24),
                  Text(
                    'Display Name',
                    style: theme.textTheme.labelLarge?.copyWith(
                      fontWeight: FontWeight.w600,
                      color: theme.colorScheme.primary,
                    ),
                  ),
                  const SizedBox(height: 8),
                  TextField(
                    controller: _nameController,
                    decoration: const InputDecoration(
                      hintText: 'Enter your name',
                      prefixIcon: Icon(Icons.person_outline),
                    ),
                    textCapitalization: TextCapitalization.words,
                  ),
                  for (final section in widget.extraSections) ...[
                    const SizedBox(height: 24),
                    section,
                  ],
                  const SizedBox(height: 32),
                ],
              ),
            ),
    );
  }
}
