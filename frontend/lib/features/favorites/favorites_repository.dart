import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../movies/movie.dart';
import 'favorite.dart';

class FavoritesRepository {
  FavoritesRepository(this._api);

  final ApiClient _api;

  Future<List<Favorite>> list() async {
    final json = await _api.get('/likes');
    try {
      return (json['likes'] as List<dynamic>)
          .map((e) => Favorite.fromJson(e as Map<String, dynamic>))
          .toList();
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  Future<Favorite> add(Movie movie) async {
    final json = await _api.put(
      '/likes/${movie.id}',
      body: {'title': movie.title, 'poster_path': movie.posterPath},
    );
    try {
      return Favorite.fromJson(json);
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  Future<void> remove(int tmdbMovieId) => _api.delete('/likes/$tmdbMovieId');
}

final favoritesRepositoryProvider = Provider<FavoritesRepository>(
  (ref) => FavoritesRepository(ref.watch(apiClientProvider)),
);
