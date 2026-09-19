import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/fake_api.dart';

/// Un usuario con el onboarding completo entra directo a Inicio.
FakeApi completedUser() => FakeApi(
  hasPreferences: true,
  favoriteIds: const [603, 27205, 157336, 155, 335984],
);

void main() {
  testWidgets('sin sesión se muestra el login', (tester) async {
    await pumpApp(tester, FakeApi());

    expect(find.text('Iniciar sesión'), findsWidgets);
    expect(find.byKey(const Key('submit_button')), findsOneWidget);
  });

  testWidgets('una contraseña corta se rechaza sin llamar a la API', (
    tester,
  ) async {
    final api = FakeApi();
    await pumpApp(tester, api);

    await login(tester, password: 'corta');

    expect(
      find.text('La contraseña debe tener entre 8 y 128 caracteres.'),
      findsOneWidget,
    );
    expect(api.calls, isEmpty);
  });

  testWidgets(
    'login correcto con onboarding completo: entra a Inicio con las dos pestañas',
    (tester) async {
      final api = completedUser();
      await pumpApp(tester, api);

      await login(tester);

      expect(find.text('Hola, mateo'), findsOneWidget);
      expect(find.text('Pídenos una recomendación'), findsOneWidget);
      expect(find.text('Inicio'), findsWidgets);
      expect(find.text('Mi perfil'), findsWidgets);
      expect(api.calls, contains('GET /api/v1/me'));
    },
  );

  testWidgets('login incorrecto muestra el error y no abre sesión', (
    tester,
  ) async {
    await pumpApp(tester, FakeApi(loginStatus: 401));

    await login(tester);

    expect(find.text('Usuario o contraseña incorrectos.'), findsOneWidget);
    expect(find.byKey(const Key('submit_button')), findsOneWidget);
  });

  testWidgets('registro: crea la cuenta, inicia sesión y lleva al onboarding', (
    tester,
  ) async {
    final api = FakeApi();
    await pumpApp(tester, api);

    await tester.tap(find.text('¿No tienes cuenta? Regístrate'));
    await tester.pumpAndSettle();
    await login(tester);

    expect(api.calls.take(2), [
      'POST /api/v1/auth/register',
      'POST /api/v1/auth/login',
    ]);
    expect(find.text('Cuéntanos tus gustos'), findsOneWidget);
  });

  testWidgets('registro con usuario existente muestra el conflicto', (
    tester,
  ) async {
    await pumpApp(tester, FakeApi(registerStatus: 409));

    await tester.tap(find.text('¿No tienes cuenta? Regístrate'));
    await tester.pumpAndSettle();
    await login(tester);

    expect(find.text('Ese nombre de usuario ya está en uso.'), findsOneWidget);
  });

  testWidgets(
    'navegar a Mi perfil y cerrar sesión vuelve al login y borra la sesión',
    (tester) async {
      await pumpApp(tester, completedUser());
      await login(tester);

      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('profile_settings_button')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('logout_button')), findsOneWidget);

      await tester.tap(find.byKey(const Key('logout_button')));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('submit_button')), findsOneWidget);
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getString('session.token'), isNull);
    },
  );

  testWidgets('una sesión guardada y vigente abre directamente en Inicio', (
    tester,
  ) async {
    await pumpApp(tester, completedUser(), loggedIn: true);

    expect(find.text('Hola, mateo'), findsOneWidget);
  });

  testWidgets('si el backend rechaza el token, la sesión se cierra sola', (
    tester,
  ) async {
    await pumpApp(
      tester,
      completedUser(),
      prefs: {
        'session.token': 'jwt-revocado',
        'session.expires_at': DateTime.now()
            .add(const Duration(minutes: 60))
            .toUtc()
            .toIso8601String(),
        'session.username': 'mateo',
      },
    );

    expect(find.byKey(const Key('submit_button')), findsOneWidget);
    final prefs = await SharedPreferences.getInstance();
    expect(prefs.getString('session.token'), isNull);
  });

  testWidgets(
    'cambiar el idioma en Mi perfil traduce la interfaz y se recuerda',
    (tester) async {
      await pumpApp(tester, completedUser());
      await login(tester);
      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('profile_settings_button')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('English'));
      await tester.pumpAndSettle();

      expect(find.text('Sign out'), findsOneWidget);
      expect(find.text('Language'), findsOneWidget);
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getString('settings.locale'), 'en');
    },
  );

  testWidgets(
    'en pantalla angosta se usa la barra inferior con las dos pestañas',
    (tester) async {
      await pumpApp(tester, completedUser(), size: const Size(400, 800));

      await login(tester);

      expect(find.byType(NavigationBar), findsOneWidget);
      expect(find.byType(NavigationRail), findsNothing);
    },
  );

  testWidgets('si /me falla se ofrece reintentar y luego se entra', (
    tester,
  ) async {
    final api = FakeApi(
      hasPreferences: true,
      favoriteIds: const [603, 27205, 157336, 155, 335984],
      failMe: true,
    );
    await pumpApp(tester, api, loggedIn: true);

    expect(find.byKey(const Key('splash_error')), findsOneWidget);

    api.failMe = false;
    await tester.tap(find.byKey(const Key('splash_retry_button')));
    await tester.pumpAndSettle();

    expect(find.text('Hola, mateo'), findsOneWidget);
  });

  testWidgets(
    'recargar sobre Mi perfil vuelve a Mi perfil una vez cargado el estado',
    (tester) async {
      tester.platformDispatcher.defaultRouteNameTestValue = '/profile';
      addTearDown(tester.platformDispatcher.clearDefaultRouteNameTestValue);

      await pumpApp(tester, completedUser(), loggedIn: true);

      expect(find.byKey(const Key('profile_header')), findsOneWidget);
      expect(find.byKey(const Key('recommendation_form')), findsNothing);
    },
  );

  testWidgets(
    'recargar sobre Mi perfil con el onboarding pendiente lleva al onboarding',
    (tester) async {
      tester.platformDispatcher.defaultRouteNameTestValue = '/profile';
      addTearDown(tester.platformDispatcher.clearDefaultRouteNameTestValue);

      await pumpApp(
        tester,
        FakeApi(hasPreferences: true, favoriteIds: const [603]),
        loggedIn: true,
      );

      expect(find.text('Paso 2 de 2'), findsOneWidget);
    },
  );
}
