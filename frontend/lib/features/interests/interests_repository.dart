import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../movies/movie.dart';
import 'interest.dart';

class InterestsRepository {
  InterestsRepository(this._api);

  final ApiClient _api;

  Future<List<Interest>> list() async {
    final json = await _api.get('/interests');
    try {
      return (json['interests'] as List<dynamic>)
          .map((e) => Interest.fromJson(e as Map<String, dynamic>))
          .toList();
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  Future<Interest> add(Movie movie) async {
    final json = await _api.put(
      '/interests/${movie.id}',
      body: {'title': movie.title, 'poster_path': movie.posterPath},
    );
    try {
      return Interest.fromJson(json);
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  Future<void> remove(int tmdbMovieId) =>
      _api.delete('/interests/$tmdbMovieId');
}

final interestsRepositoryProvider = Provider<InterestsRepository>(
  (ref) => InterestsRepository(ref.watch(apiClientProvider)),
);
