import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'movie.dart';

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
