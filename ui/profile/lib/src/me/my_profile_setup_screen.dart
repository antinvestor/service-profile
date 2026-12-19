import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import 'my_profile_repository.dart';
import 'profile_image_picker.dart';

/// First step after signing in: add a photo.
class MyProfileSetupScreen extends ConsumerStatefulWidget {
  const MyProfileSetupScreen({
    required this.onDone,
    super.key,
    this.requirePhoto = true,
    this.photoReason = 'Add a profile photo so people can recognize you',
    this.recoverLostPhoto = false,
  });

  /// Called once the profile is saved. The app remembers that setup is done
  /// and moves on.
  final Future<void> Function() onDone;

  /// Whether people without a photo have to add one to continue.
  final bool requirePhoto;

  /// Tells people without a photo why they should add one.
  final String photoReason;

  /// See [ProfileImagePicker.recoverLostPhoto].
  final bool recoverLostPhoto;

  @override
  ConsumerState<MyProfileSetupScreen> createState() =>
      _MyProfileSetupScreenState();
}

class _MyProfileSetupScreenState extends ConsumerState<MyProfileSetupScreen> {
  MyProfile? _profile;
  PickedImage? _selectedImage;
  bool _isLoading = true;
  bool _isSaving = false;

  bool get _hasPhoto => _profile?.photoUrl?.isNotEmpty ?? false;

  @override
  void initState() {
    super.initState();
    _loadProfile();
  }

  Future<void> _loadProfile() async {
    try {
      _profile = await ref.read(myProfileRepositoryProvider).load();
    } catch (e) {
      debugPrint('Could not load the profile for setup: $e');
    } finally {
      if (mounted) setState(() => _isLoading = false);
    }
  }

  Future<void> _saveAndContinue() async {
    if (_isSaving) return;
    final messenger = ScaffoldMessenger.of(context);
    final photo = _selectedImage;
    if (widget.requirePhoto && !_hasPhoto && photo == null) {
      messenger.showSnackBar(
        const SnackBar(content: Text('Please add a profile photo to continue')),
      );
      return;
    }
    setState(() => _isSaving = true);
    try {
      if (photo != null) {
        await ref.read(myProfileRepositoryProvider).save(photo: photo);
        ref.invalidate(myProfileProvider);
      }
      await widget.onDone();
    } catch (e) {
      debugPrint('Could not save the profile: $e');
      messenger.showSnackBar(
        const SnackBar(
          content: Text(
            'Could not save your photo. Check your connection and try again.',
          ),
        ),
      );
    } finally {
      if (mounted) setState(() => _isSaving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      body: SafeArea(
        child: _isLoading
            ? const Center(child: CircularProgressIndicator())
            // Scrolls on small screens and with large text.
            : CustomScrollView(
                slivers: [
                  SliverFillRemaining(
                    hasScrollBody: false,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 32,
                        vertical: 24,
                      ),
                      child: Column(
                        children: [
                          const Spacer(flex: 2),
                          Text(
                            'Set up your profile',
                            textAlign: TextAlign.center,
                            style: theme.textTheme.headlineSmall?.copyWith(
                              fontWeight: FontWeight.bold,
                            ),
                          ),
                          const SizedBox(height: 8),
                          Text(
                            _hasPhoto
                                ? 'You can update your profile photo or continue'
                                : widget.photoReason,
                            textAlign: TextAlign.center,
                            style: theme.textTheme.bodyMedium?.copyWith(
                              color: theme.colorScheme.onSurfaceVariant,
                            ),
                          ),
                          const SizedBox(height: 32),
                          ProfileImagePicker(
                            onImagePicked: (image) =>
                                setState(() => _selectedImage = image),
                            name: _profile?.name,
                            currentImageUrl: _profile?.photoUrl,
                            selectedImage: _selectedImage,
                            enabled: !_isSaving,
                            recoverLostPhoto: widget.recoverLostPhoto,
                          ),
                          const SizedBox(height: 16),
                          Text(
                            _profile?.name ?? '',
                            textAlign: TextAlign.center,
                            style: theme.textTheme.titleMedium?.copyWith(
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: 32),
                          const Spacer(flex: 2),
                          SizedBox(
                            width: double.infinity,
                            child: FilledButton(
                              onPressed: _isSaving ? null : _saveAndContinue,
                              child: _isSaving
                                  ? const SizedBox.square(
                                      dimension: 20,
                                      child: CircularProgressIndicator(
                                        strokeWidth: 2,
                                      ),
                                    )
                                  : Text(
                                      _hasPhoto
                                          ? 'Save & Continue'
                                          : 'Continue',
                                    ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
      ),
    );
  }
}
