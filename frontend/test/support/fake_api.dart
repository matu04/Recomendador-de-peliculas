import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:movie_recommender/app.dart';
import 'package:movie_recommender/core/providers.dart';
import 'package:movie_recommender/features/profile/avatar_picker.dart';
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
    this.failWatched = false,
    this.failFeedback = false,
    this.failInterests = false,
    Iterable<Map<String, dynamic>> initialRequests = const [],
    Iterable<Map<String, dynamic>> initialInterests = const [],
    Iterable<Map<String, dynamic>> initialWatched = const [],
  }) {
    requests.addAll(initialRequests);
    interests.addAll(initialInterests);
    watched.addAll(initialWatched);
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
  bool failWatched;
  bool failFeedback;
  bool failInterests;

  // ---- identidad (nombre visible y foto) ----
  /// Nombre visible del servidor; null = se usa el username.
  String? displayName;
  Uint8List? avatar;
  String? avatarContentType;
  bool failProfile = false;

  /// Si no es null, PUT /me/avatar responde este status (por ejemplo 413 o 415).
  int? avatarRejectStatus;
  final avatarUploads = <String>[];
  final likes = <Map<String, dynamic>>[];

  /// Vistas del servidor (la más reciente primero), con su puntuación o null.
  final watched = <Map<String, dynamic>>[];

  /// Colección "Me interesa" del servidor (la más reciente primero).
  final interests = <Map<String, dynamic>>[];
  int _clock = 0;

  /// Fecha creciente: cada alta posterior es más reciente que la anterior.
  String _nextTimestamp() => DateTime.utc(
    2026,
    1,
    1,
  ).add(Duration(minutes: ++_clock)).toIso8601String();

  /// Una película de "Me interesa", lista para pasar a [FakeApi.new].
  static Map<String, dynamic> interest(
    int id,
    String title, {
    required int minute,
  }) => {
    'tmdb_movie_id': id,
    'title': title,
    'poster_path': null,
    'created_at': DateTime.utc(
      2026,
      1,
      1,
    ).add(Duration(minutes: minute)).toIso8601String(),
  };

  // ---- recomendaciones ----
  /// Historial del servidor, la solicitud más reciente primero.
  final requests = <Map<String, dynamic>>[];

  /// Estados que devuelven, en orden, las consultas sucesivas de una solicitud.
  /// Cuando se agotan, el estado ya no cambia.
  List<String> pollScript = ['PROCESSING', 'COMPLETED'];

  /// Si no es null, POST /recommendations responde este error (status y cuerpo).
  (int, Map<String, dynamic>)? createError;
  bool createNetworkFailure = false;

  /// Cantidad de consultas de estado que fallan por red antes de responder bien.
  int pollNetworkFailures = 0;

  /// La consulta de estado responde 401 (sesión vencida).
  bool pollUnauthorized = false;
  bool failHistory = false;
  bool failPopular = false;

  /// Populares que devuelve TMDB falso (por defecto, el catálogo completo).
  List<(int, String, String)>? popularCatalog;
  bool failDetail = false;
  int _requestCounter = 0;

  final calls = <String>[];
  final bodies = <String, Object?>{};

  /// Idioma ("es" o "en") de cada consulta al catálogo, en orden.
  final languages = <String>[];

  /// Títulos oficiales por película e idioma. Sin traducción para el idioma
  /// pedido, TMDB devuelve el título original (el del [catalog]).
  final translations = <int, Map<String, String>>{};

  String _titleIn(int id, String fallback, String language) =>
      translations[id]?[language] ?? fallback;

  int count(String call) => calls.where((c) => c == call).length;

  http.Response _json(int status, Object body) => http.Response(
    jsonEncode(body),
    status,
    headers: {'content-type': 'application/json; charset=utf-8'},
  );

  Future<http.Response> handle(http.Request request) async {
    final key = '${request.method} ${request.url.path}';
    calls.add(key);
    final language = request.url.queryParameters['language'] ?? 'es';
    if (request.url.path.startsWith('/api/v1/movies/') &&
        request.url.path != '/api/v1/movies/genres' &&
        !request.url.path.endsWith('/poster')) {
      languages.add(language);
    }
    if (request.bodyBytes.isNotEmpty) {
      final isJson = request.headers['Content-Type']?.contains('json') ?? false;
      bodies[key] = isJson ? jsonDecode(request.body) : request.bodyBytes;
    }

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
          'display_name': displayName ?? 'mateo',
          'has_avatar': avatar != null,
          'favorites_count': likes.length,
          'min_favorites': minFavorites,
          'has_preferences': hasPreferences,
          'can_request_recommendation': likes.length >= minFavorites,
          'onboarding_completed': completed,
        });
      case 'PUT /api/v1/me/profile':
        return _updateProfile(request);
      case 'GET /api/v1/me/avatar':
        return avatar == null
            ? _json(404, {'error': 'sin foto de perfil'})
            : http.Response.bytes(
                avatar!,
                200,
                headers: {'content-type': avatarContentType!},
              );
      case 'PUT /api/v1/me/avatar':
        return _putAvatar(request);
      case 'DELETE /api/v1/me/avatar':
        avatar = null;
        avatarContentType = null;
        return http.Response('', 204);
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
        if (failPopular) {
          return _json(502, {
            'error': 'error consultando el catálogo de películas',
          });
        }
        if (failSearch) {
          return _json(502, {
            'error': 'error consultando el catálogo de películas',
          });
        }
        return _json(200, _page(popularCatalog ?? catalog, language));
      case 'GET /api/v1/movies/search':
        if (failSearch) {
          return _json(502, {
            'error': 'error consultando el catálogo de películas',
          });
        }
        final q = (request.url.queryParameters['q'] ?? '').toLowerCase();
        return _json(
          200,
          _page(
            (popularCatalog ?? catalog).where(
              (m) => m.$2.toLowerCase().contains(q),
            ),
            language,
          ),
        );
      case 'GET /api/v1/likes':
        return _json(200, {'likes': likes});
      case 'GET /api/v1/watched':
        if (failWatched) return _json(500, {'error': 'error interno'});
        return _json(200, {'watched': watched});
      case 'GET /api/v1/interests':
        if (failInterests) return _json(500, {'error': 'error interno'});
        return _json(200, {'interests': interests});
      case 'POST /api/v1/recommendations':
        return _createRecommendation(request);
      case 'GET /api/v1/recommendations':
        if (failHistory) {
          return _json(500, {'error': 'error interno'});
        }
        return _json(200, {
          'requests': [
            for (final r in requests)
              _localized(r, request.url.queryParameters['language']),
          ],
        });
    }

    final watchedMatch = RegExp(r'^/api/v1/watched/(\d+)(/rating)?$')
        .firstMatch(request.url.path);
    if (watchedMatch != null) {
      return _watchedChange(request, watchedMatch);
    }
    final interestMatch = RegExp(r'^/api/v1/interests/(\d+)$')
        .firstMatch(request.url.path);
    if (interestMatch != null) {
      return _interestChange(request, int.parse(interestMatch.group(1)!));
    }
    final feedbackMatch = RegExp(r'^/api/v1/recommendations/([\w-]+)/feedback$')
        .firstMatch(request.url.path);
    if (feedbackMatch != null) {
      return _feedbackChange(request, feedbackMatch.group(1)!);
    }

    final requestMatch = RegExp(r'^/api/v1/recommendations/([\w-]+)$')
        .firstMatch(request.url.path);
    if (requestMatch != null && request.method == 'GET') {
      return _pollRecommendation(
        requestMatch.group(1)!,
        request.url.queryParameters['language'],
      );
    }
    final posterMatch = RegExp(r'^/api/v1/movies/(\d+)/poster$')
        .firstMatch(request.url.path);
    if (posterMatch != null && request.method == 'GET') {
      if (failPoster) return _json(502, {'error': 'error consultando TMDB'});
      // El backend falso siempre elige el póster en inglés.
      return _json(200, {'poster_path': '/en${posterMatch.group(1)}.jpg'});
    }
    final detailMatch = RegExp(r'^/api/v1/movies/(\d+)$')
        .firstMatch(request.url.path);
    if (detailMatch != null && request.method == 'GET') {
      return _movieDetail(int.parse(detailMatch.group(1)!), language);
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

  /// PUT/DELETE /watched/{id} y DELETE /watched/{id}/rating con las mismas
  /// reglas que el backend: puntuar marca como vista, PUT sin rating conserva la
  /// nota y quitar de vistas borra la fila (y su nota).
  http.Response _watchedChange(http.Request request, RegExpMatch match) {
    if (failWatched) return _json(500, {'error': 'error interno'});
    final id = int.parse(match.group(1)!);
    final index = watched.indexWhere((w) => w['tmdb_movie_id'] == id);
    final ratingOnly = match.group(2) != null;
    if (request.method == 'PUT') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      final previous = index >= 0 ? watched.removeAt(index) : null;
      watched.insert(0, {
        'tmdb_movie_id': id,
        'title': body['title'],
        'poster_path': body['poster_path'],
        'rating': body['rating'] ?? previous?['rating'],
        'created_at': previous?['created_at'] ?? _nextTimestamp(),
      });
      return _json(200, watched.first);
    }
    if (request.method == 'DELETE') {
      if (ratingOnly) {
        if (index >= 0) watched[index]['rating'] = null;
      } else if (index >= 0) {
        watched.removeAt(index);
      }
      return http.Response('', 204);
    }
    return _json(404, {'error': 'no encontrado'});
  }

  /// PUT/DELETE /interests/{id}: como el backend, conserva la fecha original si
  /// ya estaba y borrar es idempotente.
  http.Response _interestChange(http.Request request, int id) {
    if (failInterests) return _json(500, {'error': 'error interno'});
    if (request.method == 'PUT') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      final index = interests.indexWhere((i) => i['tmdb_movie_id'] == id);
      final entry = {
        'tmdb_movie_id': id,
        'title': body['title'],
        'poster_path': body['poster_path'],
        'created_at': index >= 0
            ? interests[index]['created_at']
            : _nextTimestamp(),
      };
      if (index >= 0) {
        interests[index] = entry;
      } else {
        interests.insert(0, entry);
      }
      return _json(200, entry);
    }
    if (request.method == 'DELETE') {
      interests.removeWhere((i) => i['tmdb_movie_id'] == id);
      return http.Response('', 204);
    }
    return _json(404, {'error': 'no encontrado'});
  }

  /// Refleja el feedback en "Me interesa", como el backend: "me interesa" agrega
  /// la película recomendada; "no me interesa" o retirar un "me interesa" la quita.
  void _syncInterestWithFeedback(Map<String, dynamic> item, bool? interested) {
    final rec = item['recommendation'] as Map<String, dynamic>?;
    if (rec == null) return;
    final id = rec['tmdb_movie_id'] as int;
    if (interested == true) {
      if (!interests.any((i) => i['tmdb_movie_id'] == id)) {
        interests.insert(0, {
          'tmdb_movie_id': id,
          'title': rec['title'],
          'poster_path': rec['poster_path'],
          'created_at': _nextTimestamp(),
        });
      }
    } else {
      interests.removeWhere((i) => i['tmdb_movie_id'] == id);
    }
  }

  http.Response _feedbackChange(http.Request request, String requestId) {
    if (failFeedback) return _json(500, {'error': 'error interno'});
    final item = requests
        .where((r) => r['request_id'] == requestId)
        .firstOrNull;
    if (item == null) return _json(404, {'error': 'solicitud no encontrada'});
    if (request.method == 'PUT') {
      final body = jsonDecode(request.body) as Map<String, dynamic>;
      item['feedback'] = body['interested'];
      _syncInterestWithFeedback(item, body['interested'] as bool);
      return _json(200, {
        'request_id': requestId,
        'feedback': item['feedback'],
      });
    }
    if (request.method == 'DELETE') {
      if (item['feedback'] == true) _syncInterestWithFeedback(item, null);
      item['feedback'] = null;
      return http.Response('', 204);
    }
    return _json(404, {'error': 'no encontrado'});
  }

  http.Response _updateProfile(http.Request request) {
    if (failProfile) return _json(500, {'error': 'error interno'});
    final name =
        (jsonDecode(request.body) as Map<String, dynamic>)['display_name'];
    if (name is String && name.runes.length > 40) {
      return _json(400, {'error': 'nombre visible inválido'});
    }
    displayName = (name is String && name.trim().isNotEmpty) ? name : null;
    return _json(200, {
      'username': 'mateo',
      'display_name': displayName ?? 'mateo',
      'has_avatar': avatar != null,
    });
  }

  /// Reglas del backend real: tipo por el contenido y hasta 2 MiB.
  http.Response _putAvatar(http.Request request) {
    final rejected = avatarRejectStatus;
    if (rejected != null) return _json(rejected, {'error': 'rechazada'});
    final bytes = request.bodyBytes;
    if (bytes.length > 2 * 1024 * 1024) {
      return _json(413, {'error': 'la foto supera el tamaño máximo'});
    }
    final type = _sniff(bytes);
    if (type == null) return _json(415, {'error': 'imagen inválida'});
    avatarUploads.add(type);
    avatar = bytes;
    avatarContentType = type;
    return _json(200, {
      'username': 'mateo',
      'display_name': displayName ?? 'mateo',
      'has_avatar': true,
    });
  }

  static String? _sniff(Uint8List b) {
    bool starts(List<int> sig) =>
        b.length >= sig.length &&
        [for (var i = 0; i < sig.length; i++) b[i] == sig[i]].every((x) => x);
    if (starts(const [0xFF, 0xD8, 0xFF])) return 'image/jpeg';
    if (starts(const [0x89, 0x50, 0x4E, 0x47])) return 'image/png';
    return null;
  }

  http.Response _createRecommendation(http.Request httpRequest) {
    if (createNetworkFailure) {
      throw http.ClientException('sin red');
    }
    final error = createError;
    if (error != null) {
      return _json(error.$1, error.$2);
    }
    final id = 'req-${++_requestCounter}';
    final now = DateTime.now().toUtc().toIso8601String();
    final sent = httpRequest.bodyBytes.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(httpRequest.body) as Map<String, dynamic>;
    requests.insert(0, {
      'params': {
        'mood': sent['mood'] ?? '',
        'duration': sent['duration'] ?? '',
        'note': sent['note'] ?? '',
        'locale': sent['locale'] ?? 'es',
      },
      'request_id': id,
      'status': 'PENDING',
      'attempts': 0,
      'last_error': null,
      'created_at': now,
      'updated_at': now,
      'recommendation': null,
      'feedback': null,
    });
    return _json(202, {'request_id': id, 'status': 'PENDING'});
  }

  http.Response _pollRecommendation(String id, String? language) {
    if (pollUnauthorized) {
      return _json(401, {'error': 'token inválido'});
    }
    if (pollNetworkFailures > 0) {
      pollNetworkFailures--;
      throw http.ClientException('sin red');
    }
    final index = requests.indexWhere((r) => r['request_id'] == id);
    if (index < 0) {
      return _json(404, {'error': 'solicitud no encontrada'});
    }
    final item = requests[index];
    if (pollScript.isNotEmpty) {
      final status = pollScript.removeAt(0);
      item['status'] = status;
      item['attempts'] = status == 'RETRYING' ? 2 : 1;
      if (status == 'COMPLETED') {
        item['recommendation'] = nextRecommendations.isEmpty
            ? recommendedMovie
            : nextRecommendations.removeAt(0);
      }
      if (status == 'FAILED') {
        item['last_error'] =
            'No se pudo generar la recomendación por un error del servicio.';
      }
    }
    return _json(200, _localized(item, language));
  }

  /// Explicación "traducida" por el backend falso, por idioma.
  static const translatedReasoning = {
    'en': 'Because you like futuristic worlds and stories that make you think.',
  };

  /// Cantidad de consultas que responden PENDING (traduciendo) antes de entregar
  /// la traducción.
  int translationPendingPolls = 0;
  bool failPoster = false;

  /// Traducciones ya generadas ("solicitud:idioma"): el servidor real las guarda,
  /// así que pedirlas otra vez no cuenta como una llamada nueva a Groq.
  final generatedTranslations = <String>{};

  /// La solicitud con su explicación en [language] (null = como se generó).
  Map<String, dynamic> _localized(Map<String, dynamic> item, String? language) {
    final rec = item['recommendation'] as Map<String, dynamic>?;
    if (rec == null || language == null) return item;
    if ((rec['reasoning_language'] as String? ?? 'es') == language) return item;
    final key = '${item['request_id']}:$language';
    if (!generatedTranslations.contains(key)) {
      if (translationPendingPolls > 0) {
        translationPendingPolls--;
        return {
          ...item,
          'recommendation': {
            ...rec,
            'reasoning': '',
            'reasoning_language': language,
            'translation_status': 'PENDING',
          },
        };
      }
      generatedTranslations.add(key);
    }
    return {
      ...item,
      'recommendation': {
        ...rec,
        'reasoning': translatedReasoning[language] ?? rec['reasoning'],
        'reasoning_language': language,
        'translation_status': 'READY',
      },
    };
  }

  /// Películas que el backend falso recomienda, en orden, a las solicitudes que
  /// se completan; cuando se agotan, recomienda [recommendedMovie].
  final nextRecommendations = <Map<String, dynamic>>[];

  /// La película que "recomienda" el backend falso.
  static const recommendedMovie = {
    'tmdb_movie_id': 335984,
    'title': 'Blade Runner 2049',
    'poster_path': '/p335984.jpg',
    'reasoning': 'Porque te gustan los mundos futuristas y las historias que invitan a pensar.',
    'reasoning_language': 'es',
    'translation_status': 'READY',
  };

  /// Películas sin tráiler en la ficha.
  static const noTrailerIds = {264660};

  http.Response _movieDetail(int id, String language) {
    if (failDetail) {
      return _json(502, {
        'error': 'error consultando el catálogo de películas',
      });
    }
    final movie = catalog.where((m) => m.$1 == id).firstOrNull;
    if (movie == null) {
      return _json(404, {'error': 'película no encontrada'});
    }
    final title = _titleIn(movie.$1, movie.$2, language);
    return _json(200, {
      'id': movie.$1,
      'title': title,
      'overview': 'Sinopsis de $title.',
      'poster_path': '/p${movie.$1}.jpg',
      'release_date': movie.$3,
      'runtime': 136,
      'genres': [
        {'id': 878, 'name': 'Ciencia ficción'},
        {'id': 28, 'name': 'Acción'},
      ],
      'trailer': noTrailerIds.contains(id)
          ? null
          : {
              'site': 'YouTube',
              'key': 'KEY${movie.$1}ABCDE',
              'name': 'Tráiler',
            },
    });
  }

  /// Una solicitud del historial, lista para pasar a [FakeApi.new].
  static Map<String, dynamic> request(
    String id,
    String status, {
    Map<String, dynamic>? recommendation,
    DateTime? createdAt,
    int attempts = 1,
    bool? feedback,
    Map<String, dynamic>? params,
  }) {
    final at = (createdAt ?? DateTime.now()).toUtc().toIso8601String();
    return {
      'request_id': id,
      'status': status,
      'attempts': attempts,
      'last_error': null,
      'created_at': at,
      'updated_at': at,
      'recommendation': recommendation,
      'feedback': feedback,
      'params':
          params ?? {'mood': '', 'duration': '', 'note': '', 'locale': 'es'},
    };
  }

  Map<String, dynamic> _page(
    Iterable<(int, String, String)> movies,
    String language,
  ) => {
    'page': 1,
    'total_pages': 1,
    'total_results': movies.length,
    'results': [
      for (final m in movies)
        {
          'id': m.$1,
          'title': _titleIn(m.$1, m.$2, language),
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

  /// false: no espera a que termine todo (con una barra de progreso animada
  /// `pumpAndSettle` avanzaría el reloj hasta agotar el polling).
  bool settle = true,

  /// Selector de fotos falso (por defecto no se abre ningún selector real).
  AvatarPicker? avatarPicker,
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
        avatarPickerProvider.overrideWithValue(
          avatarPicker ?? FakeAvatarPicker(),
        ),
        httpClientProvider.overrideWithValue(
          MockClient((request) => api.handle(request)),
        ),
      ],
      child: const App(),
    ),
  );
  if (settle) {
    await tester.pumpAndSettle();
  } else {
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 20));
    }
  }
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

/// Selector de fotos de prueba: entrega lo configurado en [result] (null = el
/// usuario cancela) o lanza [error].
class FakeAvatarPicker implements AvatarPicker {
  FakeAvatarPicker({this.result, this.error});

  PickedImage? result;
  Object? error;
  int opened = 0;

  @override
  Future<PickedImage?> pick() async {
    opened++;
    if (error != null) throw error!;
    return result;
  }
}

/// Imágenes REALES de 1×1 píxel (el widget de la foto las decodifica). [extra] agrega
/// bytes al final para simular archivos más grandes.
Uint8List fakePng([int extra = 0]) => Uint8List.fromList([
  ...base64Decode(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==',
  ),
  ...List.filled(extra, 0),
]);

Uint8List fakeJpeg([int extra = 0]) => Uint8List.fromList([
  ...base64Decode(
    '/9j/2wCEAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk8BDg4OExETJhUVJk81LTVPT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT//AABEIAAgACAMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/AMWiiivpTyT/2Q==',
  ),
  ...List.filled(extra, 0),
]);
