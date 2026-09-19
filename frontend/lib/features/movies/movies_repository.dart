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

  Future<List<Movie>> popular() async {
    return _list(await _api.get('/movies/popular'), 'results', Movie.fromJson);
  }

  Future<List<Movie>> search(String query) async {
    final json = await _api.get(
      '/movies/search?q=${Uri.encodeQueryComponent(query)}',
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

/// Búsqueda en el catálogo; con la búsqueda vacía devuelve las populares.
final movieSearchProvider = FutureProvider.autoDispose
    .family<List<Movie>, String>((ref, query) {
      final repository = ref.watch(moviesRepositoryProvider);
      return query.isEmpty ? repository.popular() : repository.search(query);
    });

/// Ficha de una película en el idioma de la interfaz. La clave es (id, idioma).
final movieDetailProvider = FutureProvider.autoDispose
    .family<MovieDetail, (int, String)>(
      (ref, key) => ref.watch(moviesRepositoryProvider).detail(key.$1, key.$2),
    );

/// Las tres películas destacadas de Inicio: las primeras populares de TMDB (con
/// póster cuando sea posible). No usa Groq. Se conserva mientras dure la sesión
/// de la app para no volver a consultar TMDB cada vez que se abre Inicio.
final featuredMoviesProvider = FutureProvider<List<Movie>>((ref) async {
  final popular = await ref.watch(moviesRepositoryProvider).popular();
  final withPoster = popular.where((m) => m.posterPath != null).toList();
  final others = popular.where((m) => m.posterPath == null);
  return [...withPoster, ...others].take(3).toList();
});
