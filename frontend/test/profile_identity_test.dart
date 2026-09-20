import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/features/profile/avatar_picker.dart';

import 'support/fake_api.dart';

FakeApi completedUser() => FakeApi(
  hasPreferences: true,
  favoriteIds: const [603, 27205, 155, 335984, 329865],
);

Future<void> openProfile(WidgetTester tester) async {
  await tester.tap(find.text('Mi perfil').first);
  await tester.pumpAndSettle();
}

Future<void> openHome(WidgetTester tester) async {
  await tester.tap(find.text('Inicio').first);
  await tester.pumpAndSettle();
}

Future<void> openEditDialog(WidgetTester tester) async {
  await tester.tap(find.byKey(const Key('profile_edit_button')));
  await tester.pumpAndSettle();
}

Future<void> saveName(WidgetTester tester, String name) async {
  await openEditDialog(tester);
  await tester.enterText(find.byKey(const Key('display_name_field')), name);
  await tester.tap(find.byKey(const Key('display_name_save_button')));
  await tester.pumpAndSettle();
}

Future<void> logout(WidgetTester tester) async {
  await tester.tap(find.byKey(const Key('profile_settings_button')));
  await tester.pumpAndSettle();
  await tester.tap(find.byKey(const Key('logout_button')));
  await tester.pumpAndSettle();
}

String usernameShown(WidgetTester tester) =>
    tester.widget<Text>(find.byKey(const Key('profile_username'))).data!;

/// ¿El avatar con esta clave muestra una foto (y no la inicial)?
bool hasPhoto(WidgetTester tester, String key) {
  final avatar = tester.widget<CircleAvatar>(
    find.descendant(
      of: find.byKey(Key(key)),
      matching: find.byType(CircleAvatar),
    ),
  );
  return avatar.backgroundImage != null;
}

void main() {
  group('nombre visible', () {
    testWidgets(
      'sin nombre visible se usa el username en Inicio y en Mi perfil',
      (tester) async {
        await pumpApp(tester, completedUser(), loggedIn: true);
        expect(find.text('Hola, mateo'), findsOneWidget);

        await openProfile(tester);
        expect(usernameShown(tester), 'mateo');
      },
    );

    testWidgets(
      'editarlo se ve en Inicio y en Mi perfil y persiste tras salir y volver a entrar',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        await saveName(tester, '  Mateo   Sepich ');

        expect(api.bodies['PUT /api/v1/me/profile'], {
          'display_name': 'Mateo Sepich',
        });
        expect(usernameShown(tester), 'Mateo Sepich');
        expect(find.byKey(const Key('edit_profile_dialog')), findsNothing);
        await openHome(tester);
        expect(find.text('Hola, Mateo Sepich'), findsOneWidget);

        // Cerrar sesión y volver a entrar con el MISMO username.
        await openProfile(tester);
        await logout(tester);
        expect(find.byKey(const Key('submit_button')), findsOneWidget);
        await login(tester);

        expect(find.text('Hola, Mateo Sepich'), findsOneWidget);
        await openProfile(tester);
        expect(usernameShown(tester), 'Mateo Sepich');
        // El username de autenticación sigue siendo el original.
        await tester.tap(find.byKey(const Key('profile_settings_button')));
        await tester.pumpAndSettle();
        expect(
          tester.widget<Text>(find.byKey(const Key('settings_username'))).data,
          'mateo',
        );
      },
    );

    testWidgets('dejarlo vacío vuelve al username', (tester) async {
      final api = completedUser()..displayName = 'Mateo Sepich';
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);
      expect(usernameShown(tester), 'Mateo Sepich');

      await saveName(tester, '   ');

      expect(api.bodies['PUT /api/v1/me/profile'], {'display_name': null});
      expect(usernameShown(tester), 'mateo');
    });

    testWidgets('el campo se precarga con el nombre elegido', (tester) async {
      final api = completedUser()..displayName = 'Mateo Sepich';
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);
      await openEditDialog(tester);

      final field = tester.widget<TextField>(
        find.byKey(const Key('display_name_field')),
      );
      expect(field.controller!.text, 'Mateo Sepich');
    });

    testWidgets(
      'sin nombre elegido el campo queda vacío y sugiere el usuario',
      (tester) async {
        await pumpApp(tester, completedUser(), loggedIn: true);
        await openProfile(tester);
        await openEditDialog(tester);

        final field = tester.widget<TextField>(
          find.byKey(const Key('display_name_field')),
        );
        expect(field.controller!.text, isEmpty);
        expect(field.decoration!.hintText, 'mateo');
      },
    );

    testWidgets(
      'caracteres inválidos se rechazan en el cliente, sin llamar al backend',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        await saveName(tester, 'Ma\u200bteo');

        expect(
          find.text(
            'No puede incluir saltos de línea ni caracteres de control.',
          ),
          findsOneWidget,
        );
        expect(api.calls, isNot(contains('PUT /api/v1/me/profile')));
        expect(find.byKey(const Key('edit_profile_dialog')), findsOneWidget);
      },
    );

    testWidgets('el campo limita a 40 caracteres', (tester) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);
      await saveName(tester, 'x' * 60);
      expect(
        (api.bodies['PUT /api/v1/me/profile']! as Map)['display_name'],
        'x' * 40,
      );
    });

    testWidgets('si el backend falla se avisa y el diálogo sigue abierto', (
      tester,
    ) async {
      final api = completedUser()..failProfile = true;
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      await saveName(tester, 'Nuevo');

      expect(
        find.text('No se pudo guardar tu perfil. Inténtalo de nuevo.'),
        findsOneWidget,
      );
      expect(find.byKey(const Key('edit_profile_dialog')), findsOneWidget);
      expect(api.displayName, isNull);
    });
  });

  group('foto de perfil', () {
    testWidgets('subir, reemplazar y eliminar', (tester) async {
      final api = completedUser();
      final picker = FakeAvatarPicker(result: PickedImage(fakePng()));
      await pumpApp(tester, api, loggedIn: true, avatarPicker: picker);
      expect(hasPhoto(tester, 'home_avatar'), isFalse);
      await openProfile(tester);
      expect(hasPhoto(tester, 'profile_avatar'), isFalse);
      await openEditDialog(tester);
      expect(find.text('Subir foto'), findsOneWidget);
      expect(find.byKey(const Key('avatar_remove_button')), findsNothing);

      // Subir.
      await tester.tap(find.byKey(const Key('avatar_upload_button')));
      await tester.pumpAndSettle();
      expect(api.avatarUploads, ['image/png']);
      expect(api.avatar, fakePng());
      expect(find.text('Cambiar foto'), findsOneWidget);
      expect(find.byKey(const Key('avatar_remove_button')), findsOneWidget);
      expect(hasPhoto(tester, 'profile_avatar'), isTrue);

      // Reemplazar por un JPEG.
      picker.result = PickedImage(fakeJpeg());
      await tester.tap(find.byKey(const Key('avatar_upload_button')));
      await tester.pumpAndSettle();
      expect(api.avatarUploads, ['image/png', 'image/jpeg']);
      expect(api.avatar, fakeJpeg());

      // Eliminar: vuelve al avatar predeterminado.
      await tester.tap(find.byKey(const Key('avatar_remove_button')));
      await tester.pumpAndSettle();
      expect(api.calls, contains('DELETE /api/v1/me/avatar'));
      expect(api.avatar, isNull);
      expect(find.text('Subir foto'), findsOneWidget);
      expect(find.byKey(const Key('avatar_remove_button')), findsNothing);
      expect(hasPhoto(tester, 'profile_avatar'), isFalse);
    });

    testWidgets(
      'la foto aparece en Inicio y en Mi perfil, y persiste tras salir y volver a entrar',
      (tester) async {
        final api = completedUser();
        final picker = FakeAvatarPicker(result: PickedImage(fakePng()));
        await pumpApp(tester, api, loggedIn: true, avatarPicker: picker);
        await openProfile(tester);
        await openEditDialog(tester);
        await tester.tap(find.byKey(const Key('avatar_upload_button')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('edit_profile_cancel')));
        await tester.pumpAndSettle();

        expect(hasPhoto(tester, 'profile_avatar'), isTrue);
        await openHome(tester);
        expect(hasPhoto(tester, 'home_avatar'), isTrue);

        await openProfile(tester);
        await logout(tester);
        await login(tester);

        expect(hasPhoto(tester, 'home_avatar'), isTrue);
        await openProfile(tester);
        expect(hasPhoto(tester, 'profile_avatar'), isTrue);
      },
    );

    testWidgets('cancelar el selector no cambia nada', (tester) async {
      final api = completedUser();
      final picker = FakeAvatarPicker(); // result null = canceló
      await pumpApp(tester, api, loggedIn: true, avatarPicker: picker);
      await openProfile(tester);
      await openEditDialog(tester);

      await tester.tap(find.byKey(const Key('avatar_upload_button')));
      await tester.pumpAndSettle();

      expect(picker.opened, 1);
      expect(api.calls, isNot(contains('PUT /api/v1/me/avatar')));
      expect(find.byKey(const Key('avatar_error')), findsNothing);
    });

    testWidgets(
      'un archivo que no es una imagen admitida se rechaza sin subirlo',
      (tester) async {
        final api = completedUser();
        final picker = FakeAvatarPicker(
          result: PickedImage(
            Uint8List.fromList('no soy una imagen'.codeUnits),
          ),
        );
        await pumpApp(tester, api, loggedIn: true, avatarPicker: picker);
        await openProfile(tester);
        await openEditDialog(tester);

        await tester.tap(find.byKey(const Key('avatar_upload_button')));
        await tester.pumpAndSettle();

        expect(
          find.text('Elige una imagen JPEG o PNG válida.'),
          findsOneWidget,
        );
        expect(api.calls, isNot(contains('PUT /api/v1/me/avatar')));
      },
    );

    testWidgets('una foto de más de 2 MB se rechaza sin subirla', (
      tester,
    ) async {
      final api = completedUser();
      final picker = FakeAvatarPicker(
        result: PickedImage(fakePng(2 * 1024 * 1024)),
      );
      await pumpApp(tester, api, loggedIn: true, avatarPicker: picker);
      await openProfile(tester);
      await openEditDialog(tester);

      await tester.tap(find.byKey(const Key('avatar_upload_button')));
      await tester.pumpAndSettle();
      expect(find.text('La foto supera los 2 MB.'), findsOneWidget);
      expect(api.calls, isNot(contains('PUT /api/v1/me/avatar')));

      // También si el selector la descarta por tamaño antes de leerla.
      picker.error = const AvatarPickTooLarge();
      await tester.tap(find.byKey(const Key('avatar_upload_button')));
      await tester.pumpAndSettle();
      expect(find.text('La foto supera los 2 MB.'), findsOneWidget);
    });

    testWidgets(
      'si el backend rechaza la foto se explica el motivo y no cambia nada',
      (tester) async {
        final api = completedUser();
        final picker = FakeAvatarPicker(result: PickedImage(fakePng()));
        await pumpApp(tester, api, loggedIn: true, avatarPicker: picker);
        await openProfile(tester);
        await openEditDialog(tester);

        for (final (status, message) in [
          (415, 'Elige una imagen JPEG o PNG válida.'),
          (413, 'La foto supera los 2 MB.'),
          (500, 'No se pudo guardar la foto. Inténtalo de nuevo.'),
        ]) {
          api.avatarRejectStatus = status;
          await tester.tap(find.byKey(const Key('avatar_upload_button')));
          await tester.pumpAndSettle();
          expect(find.text(message), findsOneWidget, reason: '$status');
        }
        expect(api.avatar, isNull);
        expect(hasPhoto(tester, 'profile_avatar'), isFalse);
      },
    );
  });

  group('sin regresiones', () {
    testWidgets('los ajustes ya no anuncian el cambio de contraseña', (
      tester,
    ) async {
      await pumpApp(tester, completedUser(), loggedIn: true);
      await openProfile(tester);
      await tester.tap(find.byKey(const Key('profile_settings_button')));
      await tester.pumpAndSettle();

      expect(find.text('Cambiar contraseña'), findsNothing);
      expect(find.text('Próximamente'), findsNothing);
      expect(find.byKey(const Key('logout_button')), findsOneWidget);
      expect(find.byKey(const Key('language_selector')), findsOneWidget);
    });

    testWidgets('registro, inicio y cierre de sesión siguen funcionando', (
      tester,
    ) async {
      final api = FakeApi(registerStatus: 201);
      await pumpApp(tester, api);
      await login(tester);
      expect(api.calls, contains('POST /api/v1/auth/login'));
      expect(find.byKey(const Key('submit_button')), findsNothing);
    });

    testWidgets('en inglés los textos nuevos se traducen', (tester) async {
      await pumpApp(
        tester,
        completedUser(),
        loggedIn: true,
        prefs: const {'settings.locale': 'en'},
      );
      await tester.tap(find.text('My profile').first);
      await tester.pumpAndSettle();
      await openEditDialog(tester);

      expect(find.text('Edit profile'), findsOneWidget);
      expect(find.text('Display name'), findsOneWidget);
      expect(find.text('Upload photo'), findsOneWidget);
      expect(find.text('Save'), findsOneWidget);
    });
  });

  group('diseño', () {
    testWidgets(
      'móvil: perfil, edición e Inicio no desbordan con nombre largo y foto',
      (tester) async {
        final api = completedUser()
          ..displayName = 'Nombre visible de cuarenta caracteres!!'
          ..avatar = fakePng()
          ..avatarContentType = 'image/png';
        await pumpApp(tester, api, loggedIn: true, size: const Size(360, 800));
        expect(tester.takeException(), isNull);
        expect(hasPhoto(tester, 'home_avatar'), isTrue);

        await openProfile(tester);
        expect(tester.takeException(), isNull);
        expect(hasPhoto(tester, 'profile_avatar'), isTrue);

        await openEditDialog(tester);
        expect(tester.takeException(), isNull);
        expect(find.byKey(const Key('avatar_remove_button')), findsOneWidget);
      },
    );

    testWidgets('escritorio: la cabecera muestra foto, nombre y acciones', (
      tester,
    ) async {
      final api = completedUser()
        ..displayName = 'Mateo Sepich'
        ..avatar = fakeJpeg()
        ..avatarContentType = 'image/jpeg';
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 900));
      await openProfile(tester);

      expect(tester.takeException(), isNull);
      expect(usernameShown(tester), 'Mateo Sepich');
      expect(hasPhoto(tester, 'profile_avatar'), isTrue);
      expect(find.byKey(const Key('profile_edit_button')), findsOneWidget);
      expect(find.byKey(const Key('profile_settings_button')), findsOneWidget);
    });
  });
}
