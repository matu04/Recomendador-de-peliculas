import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../movies/movie.dart';
import 'watched_movie.dart';

class WatchedRepository {
  WatchedRepository(this._api);

  final ApiClient _api;

  Future<List<WatchedMovie>> list() async {
    final json = await _api.get('/watched');
    try {
      return (json['watched'] as List<dynamic>)
          .map((e) => WatchedMovie.fromJson(e as Map<String, dynamic>))
          .toList();
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  /// Marca la película como vista. Con [rating] (1 a 5) además la puntúa; sin
  /// él, el backend conserva la puntuación que ya tuviera.
  Future<WatchedMovie> mark(Movie movie, {int? rating}) async {
    final json = await _api.put(
      '/watched/${movie.id}',
      body: {
        'title': movie.title,
        'poster_path': movie.posterPath,
        'rating': ?rating,
      },
    );
    try {
      return WatchedMovie.fromJson(json);
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  /// Quita solo la puntuación: la película sigue vista.
  Future<void> clearRating(int tmdbMovieId) =>
      _api.delete('/watched/$tmdbMovieId/rating');

  /// Quita la película de vistas; su puntuación se elimina con ella.
  Future<void> remove(int tmdbMovieId) => _api.delete('/watched/$tmdbMovieId');
}

final watchedRepositoryProvider = Provider<WatchedRepository>(
  (ref) => WatchedRepository(ref.watch(apiClientProvider)),
);
