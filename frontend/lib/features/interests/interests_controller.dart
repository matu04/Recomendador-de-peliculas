import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../auth/auth_controller.dart';
import '../movies/movie.dart';
import 'interest.dart';
import 'interests_repository.dart';

/// Colección "Me interesa" del usuario, la más reciente primero. Cada cambio se
/// guarda en el backend antes de reflejarse: si falla, el estado no cambia y el
/// error llega a quien lo llamó.
///
/// Es independiente de las favoritas y de las vistas: marcar o quitar el
/// interés no toca ninguna de las dos, y una película puede estar en varias.
class InterestsController extends AsyncNotifier<List<Interest>> {
  @override
  Future<List<Interest>> build() async {
    if (ref.watch(authControllerProvider) == null) return const [];
    return ref.read(interestsRepositoryProvider).list();
  }

  Future<void> add(Movie movie) async {
    final saved = await ref.read(interestsRepositoryProvider).add(movie);
    final current = state.value ?? const <Interest>[];
    // Si ya estaba, conserva su lugar (el backend no cambia su fecha).
    final existing = current.any((i) => i.tmdbMovieId == saved.tmdbMovieId);
    state = AsyncData(
      existing
          ? [
              for (final i in current)
                i.tmdbMovieId == saved.tmdbMovieId ? saved : i,
            ]
          : [saved, ...current],
    );
  }

  Future<void> remove(int tmdbMovieId) async {
    await ref.read(interestsRepositoryProvider).remove(tmdbMovieId);
    final current = state.value ?? const <Interest>[];
    state = AsyncData(
      current.where((i) => i.tmdbMovieId != tmdbMovieId).toList(),
    );
  }
}

final interestsControllerProvider =
    AsyncNotifierProvider<InterestsController, List<Interest>>(
      InterestsController.new,
    );
