import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:movie_recommender/app.dart';
import 'package:movie_recommender/core/providers.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Backend falso: cada test define cómo responde. Registra las llamadas para
/// comprobar qué se pidió (y qué no).
class FakeBackend {
  FakeBackend(this.handler);

  final http.Response Function(http.Request request) handler;
  final calls = <String>[];

  Future<http.Response> call(http.Request request) async {
    calls.add('${request.method} ${request.url.path}');
    return handler(request);
  }
}

http.Response _json(int status, Object body) => http.Response(
  jsonEncode(body),
  status,
  headers: {'content-type': 'application/json; charset=utf-8'},
);

String _futureExpiry() =>
    DateTime.now().add(const Duration(minutes: 60)).toUtc().toIso8601String();

/// Backend feliz: registro, login y una lista de favoritos que exige el JWT.
http.Response _happyPath(http.Request request) {
  switch ('${request.method} ${request.url.path}') {
    case 'POST /api/v1/auth/register':
      return _json(201, {'id': 'u1', 'username': 'mateo'});
    case 'POST /api/v1/auth/login':
      return _json(200, {'token': 'jwt-valido', 'expires_at': _futureExpiry()});
    case 'GET /api/v1/likes':
      if (request.headers['Authorization'] != 'Bearer jwt-valido') {
        return _json(401, {'error': 'token inválido'});
      }
      return _json(200, {
        'likes': [
          {
            'tmdb_movie_id': 603,
            'title': 'The Matrix',
            'poster_path': null,
            'created_at': 'x',
          },
          {
            'tmdb_movie_id': 155,
            'title': 'The Dark Knight',
            'poster_path': null,
            'created_at': 'x',
          },
        ],
      });
  }
  return _json(404, {'error': 'no encontrado'});
}

Future<FakeBackend> _pumpApp(
  WidgetTester tester, {
  http.Response Function(http.Request request) handler = _happyPath,
  Map<String, Object> prefs = const {},
}) async {
  SharedPreferences.setMockInitialValues({'settings.locale': 'es', ...prefs});
  final sharedPreferences = await SharedPreferences.getInstance();
  final backend = FakeBackend(handler);

  await tester.pumpWidget(
    ProviderScope(
      retry: (retryCount, error) => null,
      overrides: [
        sharedPreferencesProvider.overrideWithValue(sharedPreferences),
        httpClientProvider.overrideWithValue(
          MockClient((request) => backend.call(request)),
        ),
      ],
      child: const App(),
    ),
  );
  await tester.pumpAndSettle();
  return backend;
}

Future<void> _fillAndSubmit(
  WidgetTester tester, {
  String username = 'mateo',
  String password = 'clave-segura-123',
}) async {
  await tester.enterText(find.byKey(const Key('username_field')), username);
  await tester.enterText(find.byKey(const Key('password_field')), password);
  await tester.tap(find.byKey(const Key('submit_button')));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('sin sesión se muestra el login', (tester) async {
    await _pumpApp(tester);

    expect(find.text('Iniciar sesión'), findsWidgets);
    expect(find.byKey(const Key('submit_button')), findsOneWidget);
  });

  testWidgets('una contraseña corta se rechaza sin llamar a la API', (
    tester,
  ) async {
    final backend = await _pumpApp(tester);

    await _fillAndSubmit(tester, password: 'corta');

    expect(
      find.text('La contraseña debe tener entre 8 y 128 caracteres.'),
      findsOneWidget,
    );
    expect(backend.calls, isEmpty);
  });

  testWidgets(
    'login correcto: entra a Inicio con las dos pestañas y muestra datos autenticados',
    (tester) async {
      final backend = await _pumpApp(tester);

      await _fillAndSubmit(tester);

      expect(find.text('Hola, mateo'), findsOneWidget);
      expect(find.byKey(const Key('favorites_count')), findsOneWidget);
      expect(find.text('2 películas favoritas'), findsOneWidget);
      expect(find.text('Inicio'), findsWidgets);
      expect(find.text('Mi perfil'), findsWidgets);
      expect(backend.calls, contains('GET /api/v1/likes'));
    },
  );

  testWidgets('login incorrecto muestra el error y no abre sesión', (
    tester,
  ) async {
    await _pumpApp(
      tester,
      handler: (request) => _json(401, {'error': 'credenciales inválidas'}),
    );

    await _fillAndSubmit(tester);

    expect(find.text('Usuario o contraseña incorrectos.'), findsOneWidget);
    expect(find.byKey(const Key('submit_button')), findsOneWidget);
  });

  testWidgets('registro: crea la cuenta e inicia sesión', (tester) async {
    final backend = await _pumpApp(tester);

    await tester.tap(find.text('¿No tienes cuenta? Regístrate'));
    await tester.pumpAndSettle();
    await _fillAndSubmit(tester);

    expect(backend.calls.take(2), [
      'POST /api/v1/auth/register',
      'POST /api/v1/auth/login',
    ]);
    expect(find.text('Hola, mateo'), findsOneWidget);
  });

  testWidgets('registro con usuario existente muestra el conflicto', (
    tester,
  ) async {
    await _pumpApp(
      tester,
      handler: (request) => _json(409, {'error': 'username ya registrado'}),
    );

    await tester.tap(find.text('¿No tienes cuenta? Regístrate'));
    await tester.pumpAndSettle();
    await _fillAndSubmit(tester);

    expect(find.text('Ese nombre de usuario ya está en uso.'), findsOneWidget);
  });

  testWidgets('un fallo de red muestra un mensaje de conexión', (tester) async {
    SharedPreferences.setMockInitialValues({'settings.locale': 'es'});
    final prefs = await SharedPreferences.getInstance();
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          sharedPreferencesProvider.overrideWithValue(prefs),
          httpClientProvider.overrideWithValue(
            MockClient((_) async => throw http.ClientException('sin red')),
          ),
        ],
        child: const App(),
      ),
    );
    await tester.pumpAndSettle();

    await _fillAndSubmit(tester);

    expect(
      find.text('No se pudo conectar con el servidor. Revisa tu conexión.'),
      findsOneWidget,
    );
  });

  testWidgets(
    'navegar a Mi perfil y cerrar sesión vuelve al login y borra la sesión',
    (tester) async {
      await _pumpApp(tester);
      await _fillAndSubmit(tester);

      await tester.tap(find.text('Mi perfil').first);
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
    await _pumpApp(
      tester,
      prefs: {
        'session.token': 'jwt-valido',
        'session.expires_at': _futureExpiry(),
        'session.username': 'mateo',
      },
    );

    expect(find.text('Hola, mateo'), findsOneWidget);
  });

  testWidgets('si el backend rechaza el token, la sesión se cierra sola', (
    tester,
  ) async {
    await _pumpApp(
      tester,
      prefs: {
        'session.token': 'jwt-revocado',
        'session.expires_at': _futureExpiry(),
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
      await _pumpApp(tester);
      await _fillAndSubmit(tester);
      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();

      await tester.tap(find.text('English'));
      await tester.pumpAndSettle();

      expect(find.text('Sign out'), findsOneWidget);
      expect(find.text('My profile'), findsWidgets);
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getString('settings.locale'), 'en');
    },
  );

  testWidgets(
    'en pantalla angosta se usa la barra inferior con las dos pestañas',
    (tester) async {
      tester.view.physicalSize = const Size(400, 800);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await _pumpApp(tester);

      await _fillAndSubmit(tester);

      expect(find.byType(NavigationBar), findsOneWidget);
      expect(find.byType(NavigationRail), findsNothing);
    },
  );
}
