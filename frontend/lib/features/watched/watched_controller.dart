import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../auth/auth_controller.dart';
import '../movies/movie.dart';
import 'watched_movie.dart';
import 'watched_repository.dart';

/// Películas vistas del usuario, primero la más reciente. Cada cambio se guarda
/// en el backend antes de reflejarse: si falla, el estado no cambia y el error
/// llega a quien lo llamó.
///
/// Es independiente de las favoritas: quitar una favorita no toca la vista ni su
/// puntuación, y una película puede estar en ambas listas.
class WatchedController extends AsyncNotifier<List<WatchedMovie>> {
  @override
  Future<List<WatchedMovie>> build() async {
    if (ref.watch(authControllerProvider) == null) return const [];
    return ref.read(watchedRepositoryProvider).list();
  }

  /// Marca como vista, conservando la puntuación previa si la había.
  Future<void> markWatched(Movie movie) async =>
      _store(await ref.read(watchedRepositoryProvider).mark(movie));

  /// Puntúa de 1 a 5. Implica marcarla como vista.
  Future<void> rate(Movie movie, int rating) async => _store(
    await ref.read(watchedRepositoryProvider).mark(movie, rating: rating),
  );

  /// Quita solo la puntuación; la película sigue como vista.
  Future<void> clearRating(int tmdbMovieId) async {
    await ref.read(watchedRepositoryProvider).clearRating(tmdbMovieId);
    _replace([
      for (final w in _current)
        w.tmdbMovieId == tmdbMovieId ? w.withoutRating() : w,
    ]);
  }

  /// Quita de vistas; la puntuación se elimina con la película.
  Future<void> unwatch(int tmdbMovieId) async {
    await ref.read(watchedRepositoryProvider).remove(tmdbMovieId);
    _replace(_current.where((w) => w.tmdbMovieId != tmdbMovieId).toList());
  }

  List<WatchedMovie> get _current => state.value ?? const <WatchedMovie>[];

  void _replace(List<WatchedMovie> items) => state = AsyncData(items);

  /// Deja la película guardada arriba del todo (sin duplicarla).
  void _store(WatchedMovie saved) => _replace([
    saved,
    ..._current.where((w) => w.tmdbMovieId != saved.tmdbMovieId),
  ]);
}

final watchedControllerProvider =
    AsyncNotifierProvider<WatchedController, List<WatchedMovie>>(
      WatchedController.new,
    );
