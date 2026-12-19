import 'dart:convert';

import 'package:antinvestor_api_files/antinvestor_api_files.dart' as files;
import 'package:antinvestor_api_profile/antinvestor_api_profile.dart' as pb;
import 'package:antinvestor_ui_profile/my_profile.dart';
import 'package:antinvestor_ui_profile/src/me/profile_image_picker.dart'
    show cropSettings;
import 'package:connectrpc/connect.dart';
import 'package:connectrpc/test.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_image_compress/flutter_image_compress.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:image_cropper/image_cropper.dart';
import 'package:image_picker/image_picker.dart';
import 'package:material_ui/material_ui.dart';

/// A 1x1 PNG.
final _png = base64Decode(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
);

int _crc32(List<int> data) {
  var crc = 0xFFFFFFFF;
  for (final byte in data) {
    crc ^= byte;
    for (var i = 0; i < 8; i++) {
      crc = crc.isOdd ? (crc >> 1) ^ 0xEDB88320 : crc >> 1;
    }
  }
  return crc ^ 0xFFFFFFFF;
}

/// Stands in for the phone's picture encoder.
class _Encoder extends UnsupportedFlutterImageCompress {
  @override
  Future<Uint8List> compressWithList(
    Uint8List image, {
    int minWidth = 1920,
    int minHeight = 1080,
    int quality = 95,
    int rotate = 0,
    int inSampleSize = 1,
    bool autoCorrectionAngle = true,
    CompressFormat format = CompressFormat.jpeg,
    bool keepExif = false,
  }) async {
    expect(keepExif, isFalse);
    return Uint8List.fromList([1, 2]);
  }
}

/// Stands in for the profile and files services, behind the real clients.
class _Server {
  final updates = <Map<String, String>>[];
  final uploads = <(files.UploadMetadata, Uint8List)>[];
  final saved = <MyProfileUpdate>[];
  MyProfile? me = const MyProfile(id: 'me', name: 'Amina W');
  bool uploadFails = false;
  bool deleteFails = false;
  Code? updateFails;
  Future<PickedImage> Function(PickedImage image)? prepare;
  final deleted = <String>[];

  late final repository = MyProfileRepository(
    load: () async => me,
    profileClient: () async => pb.ProfileServiceClient(_transport),
    photos: PublicImages(
      client: () async => files.FilesServiceClient(_transport),
      filesUrl: 'https://api.example.org/files/',
      prepare: (image) async => await prepare?.call(image) ?? image,
    ),
    onSaved: (update) async => saved.add(update),
  );

  late final _transport =
      (FakeTransportBuilder()
            ..unary(pb.ProfileService.update, (request, _) {
              expect(request.id, 'me');
              if (updateFails != null) {
                throw ConnectException(updateFails!, 'refused');
              }
              updates.add({
                for (final e in request.properties.fields.entries)
                  e.key: e.value.stringValue,
              });
              return pb.UpdateResponse();
            })
            ..unary(files.FilesService.deleteContent, (request, _) {
              if (deleteFails) throw StateError('offline');
              deleted.add(request.mediaId);
              return files.DeleteContentResponse(success: true);
            })
            ..client(files.FilesService.uploadContent, (requests, _) async {
              final all = await requests.toList();
              if (uploadFails) throw StateError('offline');
              uploads.add((
                all.first.metadata,
                Uint8List.fromList([for (final r in all.skip(1)) ...r.chunk]),
              ));
              return files.UploadContentResponse(
                serverName: 'service_file',
                mediaId: 'abc123',
              );
            }))
          .build();
}

class _Picker extends ImagePicker {
  _Picker({this.lost});
  final XFile? lost;
  (ImageSource, double?, double?)? asked;

  @override
  Future<XFile?> pickImage({
    required ImageSource source,
    double? maxWidth,
    double? maxHeight,
    int? imageQuality,
    CameraDevice preferredCameraDevice = CameraDevice.rear,
    bool requestFullMetadata = true,
  }) async {
    asked = (source, maxWidth, maxHeight);
    return XFile('/tmp/photo.jpg');
  }

  @override
  Future<LostDataResponse> retrieveLostData() async => lost == null
      ? LostDataResponse.empty()
      : LostDataResponse(file: lost, type: RetrieveType.image);
}

void main() {
  const photoUrl =
      'https://api.example.org/files/v1/public/media/api.example.org/abc123';
  final photo = PickedImage(bytes: _png, fileName: 'me.png');
  late _Server server;

  setUp(() => server = _Server());

  Future<void> pump(WidgetTester tester, Widget child) => tester.pumpWidget(
    ProviderScope(
      overrides: [
        myProfileRepositoryProvider.overrideWithValue(server.repository),
      ],
      child: MaterialApp(home: child),
    ),
  );

  /// What the platform's picker and cropper would do.
  void pick(WidgetTester tester) => tester
      .widget<ProfileImagePicker>(find.byType(ProfileImagePicker))
      .onImagePicked(photo);

  group('saving', () {
    test(
      'uploads a photo anyone can open and puts it on the profile',
      () async {
        final big = Uint8List.fromList(List.generate(600000, (i) => i % 251));
        await server.repository.save(
          photo: PickedImage(bytes: big, fileName: 'me.jpg'),
        );
        final (metadata, sent) = server.uploads.single;
        expect(sent, big);
        expect(metadata.totalSize.toInt(), big.length);
        expect(
          metadata.visibility,
          files.MediaMetadata_Visibility.VISIBILITY_PUBLIC,
        );
        expect(server.updates, [
          {'avatar_url': photoUrl},
        ]);
        expect(server.saved.single.photoUrl, photoUrl);
        expect(server.saved.single.name, isNull);
      },
    );

    test('saves name and photo together', () async {
      await server.repository.save(name: ' Amina Wanjiru ', photo: photo);
      expect(server.updates, [
        {'name': 'Amina Wanjiru', 'avatar_url': photoUrl},
      ]);
    });

    test('removing a photo reaches the server', () async {
      await server.repository.save(removePhoto: true);
      expect(server.updates, [
        {'avatar_url': ''},
      ]);
      expect(server.saved.single.photoUrl, '');
    });

    test('sends nothing when nothing changed', () async {
      await server.repository.save(name: 'Amina W');
      await server.repository.save(name: '  ');
      expect(server.updates, isEmpty);
      expect(server.saved, isEmpty);
    });

    test('a failed upload leaves the profile alone', () async {
      server.uploadFails = true;
      await expectLater(
        server.repository.save(name: 'New', photo: photo),
        throwsA(anything),
      );
      expect(server.updates, isEmpty);
      expect(server.saved, isEmpty);
    });

    test('replacing or removing a photo deletes its file', () async {
      server.me = const MyProfile(
        id: 'me',
        photoUrl: 'https://api.example.org/files/v1/public/media/stawi.org/old',
      );
      await server.repository.save(name: 'New name');
      expect(server.deleted, isEmpty);
      await server.repository.save(photo: photo);
      // What was just uploaded can be recognised and deleted again.
      server.me = MyProfile(id: 'me', photoUrl: server.saved.last.photoUrl);
      await server.repository.save(removePhoto: true);
      expect(server.deleted, ['old', 'abc123']);

      server.deleteFails = true;
      await server.repository.save(removePhoto: true);
      expect(server.saved, hasLength(4), reason: 'the save still counts');
    });

    test('a photo is deleted again only if the profile refuses it', () async {
      for (final code in [Code.permissionDenied, Code.unavailable]) {
        server.updateFails = code;
        await expectLater(
          server.repository.save(photo: photo),
          throwsA(isA<ConnectException>()),
        );
      }
      expect(server.deleted, ['abc123']);
      expect(server.saved, isEmpty);
    });

    test('what the camera saved in a photo does not go up', () async {
      TestWidgetsFlutterBinding.ensureInitialized();
      FlutterImageCompressPlatform.instance = _Encoder();
      server.prepare = PublicImages.withoutMetadata;
      await server.repository.save(photo: photo);
      expect(server.uploads.single.$2, [1, 2]);

      // Without the phone's encoder: a note in the file is left out.
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      addTearDown(() => debugDefaultTargetPlatformOverride = null);
      final note = utf8.encode('Place\x00Nairobi');
      final noted = Uint8List.fromList([
        ..._png.sublist(0, 33),
        ...(ByteData(4)..setUint32(0, note.length)).buffer.asUint8List(),
        ...utf8.encode('tEXt'),
        ...note,
        ...(ByteData(4)
              ..setUint32(0, _crc32([...utf8.encode('tEXt'), ...note])))
            .buffer
            .asUint8List(),
        ..._png.sublist(33),
      ]);
      expect(latin1.decode(noted), contains('Nairobi'));
      final clean = await PublicImages.withoutMetadata(
        PickedImage(bytes: noted, fileName: 'me.png'),
      );
      expect(clean.mimeType, 'image/png');
      expect(latin1.decode(clean.bytes), isNot(contains('Nairobi')));
    });

    test('only our own public pictures have a media id', () {
      String? id(String? url) =>
          PublicImages.mediaId('https://api.example.org/files', url);
      expect(id(photoUrl), 'abc123');
      expect(
        id('https://api.example.org/files/v1/public/media/service_file/a_1'),
        'a_1',
      );
      for (final url in [
        null,
        '',
        'mxc://stawi.org/abc123',
        'https://example.com/v1/public/media/stawi.org/abc123',
        'https://api.example.org.evil.com/files/v1/public/media/stawi.org/a',
        'https://api.example.org/files/v1/public/media/../../../other',
        '$photoUrl/thumbnail',
        '$photoUrl?next=x',
      ]) {
        expect(id(url), isNull, reason: '$url');
      }
    });

    test('needs a signed-in person', () async {
      server.me = null;
      await expectLater(
        server.repository.save(name: 'New'),
        throwsA(isA<StateError>()),
      );
    });
  });

  group('picker', () {
    Future<(_Picker, List<PickedImage>)> pumpPicker(
      WidgetTester tester, {
      XFile? lost,
      bool cancelCrop = false,
    }) async {
      final picker = _Picker(lost: lost);
      final picked = <PickedImage>[];
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ProfileImagePicker(
              name: 'Amina W',
              onImagePicked: picked.add,
              recoverLostPhoto: lost != null,
              picker: picker,
              crop: (_) async => cancelCrop ? null : _png,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      return (picker, picked);
    }

    testWidgets('the platform shrinks the photo before it is cropped', (
      tester,
    ) async {
      final (picker, picked) = await pumpPicker(tester);
      expect(find.text('AW'), findsOneWidget);
      await tester.tap(find.byType(ProfileImagePicker));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Take a photo'));
      await tester.pumpAndSettle();
      expect(picker.asked, (ImageSource.camera, 1024.0, 1024.0));
      expect(picked.single.bytes, _png);
      expect(picked.single.mimeType, 'image/png');
    });

    testWidgets('closing the cropper picks nothing', (tester) async {
      final (_, picked) = await pumpPicker(tester, cancelCrop: true);
      await tester.tap(find.byType(ProfileImagePicker));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Choose from gallery'));
      await tester.pumpAndSettle();
      expect(picked, isEmpty);
    });

    testWidgets('recovers a photo taken before Android closed the app', (
      tester,
    ) async {
      final (_, picked) = await pumpPicker(tester, lost: XFile('/tmp/a.jpg'));
      expect(picked, hasLength(1));
    });
  });

  test('the crop screen uses the colours of the app', () {
    AndroidUiSettings crop(ThemeData theme) =>
        cropSettings(theme).whereType<AndroidUiSettings>().single;
    final light = ThemeData(
      colorScheme: ColorScheme.fromSeed(seedColor: Colors.teal),
    );
    expect(crop(light).toolbarColor, light.colorScheme.surface);
    expect(crop(light).toolbarWidgetColor, light.colorScheme.onSurface);
    expect(crop(light).statusBarLight, isTrue);

    final dark = ThemeData(
      colorScheme: ColorScheme.fromSeed(
        seedColor: Colors.teal,
        brightness: Brightness.dark,
      ),
      appBarTheme: const AppBarTheme(
        backgroundColor: Colors.teal,
        foregroundColor: Colors.white,
      ),
    );
    expect(crop(dark).toolbarColor, Colors.teal);
    expect(crop(dark).toolbarWidgetColor, Colors.white);
    expect(crop(dark).backgroundColor, dark.colorScheme.surface);
    expect(crop(dark).statusBarLight, isFalse);
    expect(crop(dark).navBarLight, isFalse);
  });

  group('setup screen', () {
    testWidgets('asks for a photo, saves it and moves on', (tester) async {
      var done = 0;
      await pump(tester, MyProfileSetupScreen(onDone: () async => done++));
      await tester.pumpAndSettle();
      expect(find.text('Amina W'), findsOneWidget);

      await tester.tap(find.text('Continue'));
      await tester.pump();
      expect(
        find.text('Please add a profile photo to continue'),
        findsOneWidget,
      );
      expect(done, 0);

      pick(tester);
      await tester.pump();
      await tester.tap(find.text('Continue'));
      await tester.pump(const Duration(seconds: 1));
      expect(server.updates, [
        {'avatar_url': photoUrl},
      ]);
      expect(done, 1);
    });

    testWidgets('stays when saving fails', (tester) async {
      server.uploadFails = true;
      var done = 0;
      await pump(tester, MyProfileSetupScreen(onDone: () async => done++));
      await tester.pumpAndSettle();
      pick(tester);
      await tester.pump();
      await tester.tap(find.text('Continue'));
      await tester.pump(const Duration(seconds: 1));
      expect(find.textContaining('Could not save your photo'), findsOneWidget);
      expect(done, 0);
      expect(find.text('Continue'), findsOneWidget);
    });

    testWidgets('a photo can be optional', (tester) async {
      var done = 0;
      await pump(
        tester,
        MyProfileSetupScreen(requirePhoto: false, onDone: () async => done++),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Continue'));
      await tester.pump(const Duration(seconds: 1));
      expect(done, 1);
      expect(server.updates, isEmpty);
    });

    testWidgets('fits a small screen with large text', (tester) async {
      tester.view.physicalSize = const Size(320, 480);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      tester.platformDispatcher.textScaleFactorTestValue = 2;
      addTearDown(tester.platformDispatcher.clearAllTestValues);
      await pump(tester, MyProfileSetupScreen(onDone: () async {}));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await tester.ensureVisible(find.text('Continue'));
    });
  });

  group('edit screen', () {
    testWidgets('saves the name, the photo and the app\'s own fields', (
      tester,
    ) async {
      final calls = <String>[];
      await pump(
        tester,
        MyProfileEditScreen(
          onDone: () => calls.add('done'),
          extraSections: const [Text('My own field')],
          onSaveExtras: () async => calls.add('extras'),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('My own field'), findsOneWidget);
      expect(find.text('Tap to add a photo'), findsOneWidget);

      pick(tester);
      await tester.pump();
      // The first photo has to stay visible until it is saved.
      expect(
        tester
            .widget<ProfileImagePicker>(find.byType(ProfileImagePicker))
            .selectedImage,
        photo,
      );
      await tester.enterText(find.byType(TextField), 'Amina Wanjiru');
      await tester.tap(find.text('Save'));
      await tester.pump(const Duration(seconds: 1));
      expect(server.updates, [
        {'name': 'Amina Wanjiru', 'avatar_url': photoUrl},
      ]);
      expect(calls, ['extras', 'done']);
    });

    testWidgets('removing a photo is confirmed and saved', (tester) async {
      server.me = const MyProfile(
        id: 'me',
        name: 'Amina W',
        photoUrl: 'mxc://stawi.org/old',
      );
      await pump(tester, MyProfileEditScreen(onDone: () {}));
      await tester.pumpAndSettle();
      // An address that cannot be opened falls back to initials.
      expect(find.text('AW'), findsOneWidget);

      await tester.tap(find.text('Remove photo'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Remove'));
      await tester.pumpAndSettle();
      expect(find.text('Tap to add a photo'), findsOneWidget);
      await tester.tap(find.text('Save'));
      await tester.pump(const Duration(seconds: 1));
      expect(server.updates, [
        {'avatar_url': ''},
      ]);
    });

    testWidgets('stays open when the app\'s own fields fail', (tester) async {
      var done = false;
      await pump(
        tester,
        MyProfileEditScreen(
          onDone: () => done = true,
          onSaveExtras: () async => throw StateError('offline'),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Save'));
      await tester.pump(const Duration(seconds: 1));
      expect(done, isFalse);
      expect(
        find.textContaining('Could not save your profile'),
        findsOneWidget,
      );
    });
  });
}
