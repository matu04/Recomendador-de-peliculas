import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'movie.dart';
import 'movie_detail.dart';

/// Catálogo de películas. Todo pasa por la API propia: la app nunca habla con TMDB.
class MoviesRepository {
  MoviesRepository(this._api);

  final ApiClient _api;

  Future<List<Genre>> genres(String language) async {
    final json = await _api.get('/movies/genres?language=$language');
    return _list(json, 'genres', Genre.fromJson);
  }

  /// Populares de TMDB con los títulos en [language] ("es" o "en").
  Future<List<Movie>> popular(String language) async {
    return _list(
      await _api.get('/movies/popular?language=$language'),
      'results',
      Movie.fromJson,
    );
  }

  Future<List<Movie>> search(String query, String language) async {
    final json = await _api.get(
      '/movies/search?q=${Uri.encodeQueryComponent(query)}&language=$language',
    );
    return _list(json, 'results', Movie.fromJson);
  }

  Future<MovieDetail> detail(int id, String language) async {
    final json = await _api.get('/movies/$id?language=$language');
    try {
      return MovieDetail.fromJson(json);
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  /// Póster oficial en inglés de la película (con alternativas sin texto o el
  /// principal, resueltas por el backend), sin importar el idioma de la interfaz.
  /// Null si la película no tiene ninguno.
  Future<String?> poster(int id) async {
    final json = await _api.get('/movies/$id/poster');
    final path = json['poster_path'];
    if (path is! String) throw const ApiException.invalidResponse();
    return path.isEmpty ? null : path;
  }

  List<T> _list<T>(
    Map<String, dynamic> json,
    String key,
    T Function(Map<String, dynamic>) parse,
  ) {
    try {
      return (json[key] as List<dynamic>)
          .map((e) => parse(e as Map<String, dynamic>))
          .toList();
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }
}

final moviesRepositoryProvider = Provider<MoviesRepository>(
  (ref) => MoviesRepository(ref.watch(apiClientProvider)),
);

/// Géneros en el idioma de la interfaz ("es" o "en"). El backend los cachea.
final genresProvider = FutureProvider.autoDispose.family<List<Genre>, String>(
  (ref, language) => ref.watch(moviesRepositoryProvider).genres(language),
);

/// Búsqueda en el catálogo; con la búsqueda vacía devuelve las populares. La
/// clave es (texto, idioma): los títulos llegan en el idioma de la interfaz.
final movieSearchProvider = FutureProvider.autoDispose
    .family<List<Movie>, (String, String)>((ref, key) {
      final repository = ref.watch(moviesRepositoryProvider);
      final (query, language) = key;
      return query.isEmpty
          ? repository.popular(language)
          : repository.search(query, language);
    });

/// Ficha de una película en el idioma de la interfaz. La clave es (id, idioma).
final movieDetailProvider = FutureProvider.autoDispose
    .family<MovieDetail, (int, String)>(
      (ref, key) => ref.watch(moviesRepositoryProvider).detail(key.$1, key.$2),
    );

/// Título oficial de una película ya guardada (favorita, vista, "Me interesa",
/// historial) en el idioma de la interfaz. Reutiliza la ficha de TMDB, así que
/// no hace falta volver a registrar la película. Solo se conserva si salió bien:
/// un error se reintenta la próxima vez que se muestre.
final movieTitleProvider = FutureProvider.autoDispose
    .family<String, (int, String)>((ref, key) async {
      final detail = await ref.watch(movieDetailProvider(key).future);
      ref.keepAlive();
      return detail.title;
    });

/// Póster que se muestra para una película, siempre el original en inglés (ver
/// [MoviesRepository.poster]). No depende del idioma. Solo se conserva si salió
/// bien: un error se reintenta la próxima vez que se muestre el póster.
final englishPosterProvider = FutureProvider.autoDispose.family<String?, int>((
  ref,
  movieId,
) async {
  final path = await ref.watch(moviesRepositoryProvider).poster(movieId);
  ref.keepAlive();
  return path;
});

/// Cantidad de películas destacadas de Inicio.
const featuredMovieCount = 4;

/// Las películas destacadas de Inicio: las primeras populares de TMDB (con
/// póster cuando sea posible), con los títulos en el idioma de la interfaz. No
/// usa Groq. Se conserva mientras dure la sesión de la app para no volver a
/// consultar TMDB cada vez que se abre Inicio.
final featuredMoviesProvider = FutureProvider.family<List<Movie>, String>((
  ref,
  language,
) async {
  final popular = await ref.watch(moviesRepositoryProvider).popular(language);
  final withPoster = popular.where((m) => m.posterPath != null).toList();
  final others = popular.where((m) => m.posterPath == null);
  return [...withPoster, ...others].take(featuredMovieCount).toList();
});
