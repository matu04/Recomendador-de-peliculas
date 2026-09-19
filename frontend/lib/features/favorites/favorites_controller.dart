import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../auth/auth_controller.dart';
import '../me/me_controller.dart';
import '../movies/movie.dart';
import 'favorite.dart';
import 'favorites_repository.dart';

/// Favoritas del usuario, primero la más reciente. Cada cambio se guarda en el
/// backend de inmediato (así el onboarding se puede retomar) y refresca el
/// estado propio para que el contador y el bloqueo se actualicen.
class FavoritesController extends AsyncNotifier<List<Favorite>> {
  @override
  Future<List<Favorite>> build() async {
    if (ref.watch(authControllerProvider) == null) return const [];
    return ref.read(favoritesRepositoryProvider).list();
  }

  Future<void> add(Movie movie) async {
    final saved = await ref.read(favoritesRepositoryProvider).add(movie);
    final current = state.value ?? const <Favorite>[];
    state = AsyncData([
      saved,
      ...current.where((f) => f.tmdbMovieId != saved.tmdbMovieId),
    ]);
    await _refreshMe();
  }

  Future<void> remove(int tmdbMovieId) async {
    await ref.read(favoritesRepositoryProvider).remove(tmdbMovieId);
    final current = state.value ?? const <Favorite>[];
    state = AsyncData(
      current.where((f) => f.tmdbMovieId != tmdbMovieId).toList(),
    );
    await _refreshMe();
  }

  /// El cambio ya quedó guardado; si solo falla refrescar el contador, no es
  /// un error del usuario y la próxima carga lo corrige.
  Future<void> _refreshMe() async {
    try {
      await ref.read(meControllerProvider.notifier).refresh();
    } on Object {
      ref.invalidate(meControllerProvider);
    }
  }
}

final favoritesControllerProvider =
    AsyncNotifierProvider<FavoritesController, List<Favorite>>(
      FavoritesController.new,
    );
