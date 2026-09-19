import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:movie_recommender/app.dart';
import 'package:movie_recommender/core/providers.dart';
import 'package:shared_preferences/shared_preferences.dart';

const validToken = 'jwt-valido';
const minFavorites = 5;

/// Catálogo falso: ids y títulos reales de TMDB, sin pósters.
const catalog = <(int, String, String)>[
  (603, 'The Matrix', '1999-03-31'),
  (27205, 'Inception', '2010-07-15'),
  (157336, 'Interstellar', '2014-11-05'),
  (155, 'The Dark Knight', '2008-07-16'),
  (335984, 'Blade Runner 2049', '2017-10-04'),
  (329865, 'Arrival', '2016-11-10'),
  (264660, 'Ex Machina', '2015-01-21'),
  (438631, 'Dune', '2021-09-15'),
];

const _genresEs = {
  28: 'Acción',
  878: 'Ciencia ficción',
  35: 'Comedia',
  27: 'Terror',
};
const _genresEn = {
  28: 'Action',
  878: 'Science Fiction',
  35: 'Comedy',
  27: 'Horror',
};

/// Backend falso con estado: reproduce los contratos reales (auth, /me,
/// preferencias, géneros, catálogo y favoritas) sin red. Registra las llamadas
/// y los últimos cuerpos enviados para que los tests verifiquen qué se pidió.
class FakeApi {
  FakeApi({
    this.hasPreferences = false,
    Iterable<int> favoriteIds = const [],
    this.preferences,
    this.loginStatus = 200,
    this.registerStatus = 201,
    this.failPreferences = false,
    this.failMe = false,
    this.failGenres = false,
    this.failSearch = false,
    this.failLikes = false,
  }) {
    for (final id in favoriteIds) {
      final movie = catalog.firstWhere(
        (m) => m.$1 == id,
        orElse: () => (id, 'Película $id', ''),
      );
      likes.add({
        'tmdb_movie_id': movie.$1,
        'title': movie.$2,
        'poster_path': null,
        'created_at': 'x',
      });
    }
  }

  bool hasPreferences;
  Map<String, dynamic>? preferences;
  final int loginStatus;
  final int registerStatus;
  bool failPreferences;
  bool failMe;
  bool failGenres;
  bool failSearch;
  bool failLikes;
  final likes = <Map<String, dynamic>>[];

  final calls = <String>[];
  final bodies = <String, Object?>{};

  int count(String call) => calls.where((c) => c == call).length;

  http.Response _json(int status, Object body) => http.Response(
    jsonEncode(body),
    status,
    headers: {'content-type': 'application/json; charset=utf-8'},
  );

  Future<http.Response> handle(http.Request request) async {
    final key = '${request.method} ${request.url.path}';
    calls.add(key);
    if (request.body.isNotEmpty) bodies[key] = jsonDecode(request.body);

    final isAuthEndpoint = request.url.path.startsWith('/api/v1/auth/');
    if (!isAuthEndpoint &&
        request.headers['Authorization'] != 'Bearer $validToken') {
      return _json(401, {'error': 'token inválido'});
    }

    switch (key) {
      case 'POST /api/v1/auth/register':
        return registerStatus == 201
            ? _json(201, {'id': 'u1', 'username': 'mateo'})
            : _json(registerStatus, {'error': 'username ya registrado'});
      case 'POST /api/v1/auth/login':
        return loginStatus == 200
            ? _json(200, {
                'token': validToken,
                'expires_at': DateTime.now()
                    .add(const Duration(minutes: 60))
                    .toUtc()
                    .toIso8601String(),
              })
            : _json(loginStatus, {'error': 'credenciales inválidas'});
      case 'GET /api/v1/me':
        if (failMe) {
          return _json(500, {'error': 'error interno'});
        }
        final completed = hasPreferences && likes.length >= minFavorites;
        return _json(200, {
          'id': 'u1',
          'username': 'mateo',
          'favorites_count': likes.length,
          'min_favorites': minFavorites,
          'has_preferences': hasPreferences,
          'can_request_recommendation': likes.length >= minFavorites,
          'onboarding_completed': completed,
        });
      case 'GET /api/v1/me/preferences':
        return _json(200, {
          'favorite_genre_ids': preferences?['favorite_genre_ids'] ?? [],
          'avoided_genre_ids': preferences?['avoided_genre_ids'] ?? [],
          'taste_description': preferences?['taste_description'] ?? '',
          'configured': hasPreferences,
        });
      case 'PUT /api/v1/me/preferences':
        if (failPreferences) {
          return _json(400, {'error': 'preferencias inválidas'});
        }
        preferences = jsonDecode(request.body) as Map<String, dynamic>;
        hasPreferences = true;
        return _json(200, {...preferences!, 'configured': true});
      case 'GET /api/v1/movies/genres':
        if (failGenres) {
          return _json(502, {
            'error': 'error consultando el catálogo de películas',
          });
        }
        final names = request.url.queryParameters['language'] == 'en'
            ? _genresEn
            : _genresEs;
        return _json(200, {
          'genres': [
            for (final e in names.entries) {'id': e.key, 'name': e.value},
          ],
        });
      case 'GET /api/v1/movies/popular':
        if (failSearch) {
          return _json(502, {
            'error': 'error consultando el catálogo de películas',
          });
        }
        return _json(200, _page(catalog));
      case 'GET /api/v1/movies/search':
        if (failSearch) {
          return _json(502, {
            'error': 'error consultando el catálogo de películas',
          });
        }
        final q = (request.url.queryParameters['q'] ?? '').toLowerCase();
        return _json(
          200,
          _page(catalog.where((m) => m.$2.toLowerCase().contains(q))),
        );
      case 'GET /api/v1/likes':
        return _json(200, {'likes': likes});
    }

    final likeMatch = RegExp(r'^/api/v1/likes/(\d+)$')
        .firstMatch(request.url.path);
    if (likeMatch != null) {
      if (failLikes) return _json(500, {'error': 'error interno'});
      final id = int.parse(likeMatch.group(1)!);
      if (request.method == 'PUT') {
        final body = jsonDecode(request.body) as Map<String, dynamic>;
        likes.removeWhere((l) => l['tmdb_movie_id'] == id);
        likes.insert(0, {
          'tmdb_movie_id': id,
          'title': body['title'],
          'poster_path': body['poster_path'],
          'created_at': 'x',
        });
        return _json(200, likes.first);
      }
      if (request.method == 'DELETE') {
        likes.removeWhere((l) => l['tmdb_movie_id'] == id);
        return http.Response('', 204);
      }
    }
    return _json(404, {'error': 'no encontrado'});
  }

  Map<String, dynamic> _page(Iterable<(int, String, String)> movies) => {
    'page': 1,
    'total_pages': 1,
    'total_results': movies.length,
    'results': [
      for (final m in movies)
        {
          'id': m.$1,
          'title': m.$2,
          'poster_path': '',
          'overview': '',
          'release_date': m.$3,
        },
    ],
  };
}

/// Monta la app completa contra un [FakeApi]. Por defecto sin sesión y en español.
Future<void> pumpApp(
  WidgetTester tester,
  FakeApi api, {
  Map<String, Object> prefs = const {},
  bool loggedIn = false,
  Size size = const Size(900, 2400),
}) async {
  // Ventana alta: las listas construyen sus filas de forma perezosa y así todas
  // quedan disponibles para los tests. Los tests de diseño pasan su propio tamaño.
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  SharedPreferences.setMockInitialValues({
    'settings.locale': 'es',
    if (loggedIn) ...{
      'session.token': validToken,
      'session.expires_at': DateTime.now()
          .add(const Duration(minutes: 60))
          .toUtc()
          .toIso8601String(),
      'session.username': 'mateo',
    },
    ...prefs,
  });
  final sharedPreferences = await SharedPreferences.getInstance();
  await tester.pumpWidget(
    ProviderScope(
      retry: (retryCount, error) => null,
      overrides: [
        sharedPreferencesProvider.overrideWithValue(sharedPreferences),
        httpClientProvider.overrideWithValue(
          MockClient((request) => api.handle(request)),
        ),
      ],
      child: const App(),
    ),
  );
  await tester.pumpAndSettle();
}

Future<void> login(
  WidgetTester tester, {
  String username = 'mateo',
  String password = 'clave-segura-123',
}) async {
  await tester.enterText(find.byKey(const Key('username_field')), username);
  await tester.enterText(find.byKey(const Key('password_field')), password);
  await tester.tap(find.byKey(const Key('submit_button')));
  await tester.pumpAndSettle();
}
