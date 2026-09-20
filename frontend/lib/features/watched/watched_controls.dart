import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/toggle_action_button.dart';
import '../../l10n/app_localizations.dart';
import '../movies/movie.dart';
import 'star_rating.dart';
import 'watched_controller.dart';
import 'watched_movie.dart';

/// Ejecuta un cambio de vistas o puntuación y, si falla, avisa con un mensaje
/// genérico (el estado no cambia porque el controlador solo actualiza tras
/// guardar).
Future<void> runWatchedChange(
  BuildContext context,
  Future<void> Function() change,
) async {
  final messenger = ScaffoldMessenger.of(context);
  final message = AppLocalizations.of(context).favoriteChangeError;
  try {
    await change();
  } on Object {
    messenger.showSnackBar(SnackBar(content: Text(message)));
  }
}

/// Quita de vistas. Si la película está puntuada avisa antes, porque la
/// puntuación se elimina junto con ella; sin puntuación quita directamente.
Future<void> confirmAndUnwatch(
  BuildContext context,
  WidgetRef ref, {
  required int movieId,
  required bool hasRating,
}) async {
  if (hasRating) {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) {
        final l10n = AppLocalizations.of(context);
        return AlertDialog(
          key: const Key('unwatch_dialog'),
          title: Text(l10n.unwatchConfirmTitle),
          content: Text(l10n.unwatchConfirmBody),
          actions: [
            TextButton(
              key: const Key('unwatch_cancel_button'),
              onPressed: () => Navigator.of(context).pop(false),
              child: Text(l10n.cancelButton),
            ),
            FilledButton(
              key: const Key('unwatch_confirm_button'),
              onPressed: () => Navigator.of(context).pop(true),
              child: Text(l10n.unwatchConfirmAction),
            ),
          ],
        );
      },
    );
    if (confirmed != true || !context.mounted) return;
  }
  await runWatchedChange(
    context,
    () => ref.read(watchedControllerProvider.notifier).unwatch(movieId),
  );
}

/// Alternar "vista" en la ficha de una película. Marcarla es inmediato; quitarla
/// avisa si tiene puntuación (se elimina con ella).
class WatchedToggleButton extends ConsumerWidget {
  const WatchedToggleButton({super.key, required this.movie});

  final Movie movie;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final watched = (ref.watch(watchedControllerProvider).value ?? const [])
        .where((w) => w.tmdbMovieId == movie.id)
        .firstOrNull;
    final controller = ref.read(watchedControllerProvider.notifier);

    return ToggleActionButton(
      key: const Key('detail_watched_button'),
      icon: Icons.visibility_outlined,
      selectedIcon: Icons.visibility_rounded,
      selected: watched != null,
      label: watched == null
          ? l10n.detailMarkWatched
          : l10n.detailRemoveWatched,
      onPressed: () => watched == null
          ? runWatchedChange(context, () => controller.markWatched(movie))
          : confirmAndUnwatch(
              context,
              ref,
              movieId: movie.id,
              hasRating: watched.rating != null,
            ),
    );
  }
}

/// Puntuación de 1 a 5 estrellas de la ficha (lo que además marca la película
/// como vista) y la opción de quitar solo la puntuación.
class RatingControl extends ConsumerWidget {
  const RatingControl({super.key, required this.movie});

  final Movie movie;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final watched = (ref.watch(watchedControllerProvider).value ?? const [])
        .where((w) => w.tmdbMovieId == movie.id)
        .firstOrNull;
    final controller = ref.read(watchedControllerProvider.notifier);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(l10n.detailYourRating, style: text.titleSmall),
        const SizedBox(height: AppSpacing.xs),
        Wrap(
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: AppSpacing.sm,
          children: [
            StarRating(
              keyPrefix: 'detail_star',
              rating: watched?.rating,
              onChanged: (stars) => runWatchedChange(
                context,
                () => controller.rate(movie, stars),
              ),
            ),
            if (watched?.rating != null)
              TextButton(
                key: const Key('detail_clear_rating_button'),
                onPressed: () => runWatchedChange(
                  context,
                  () => controller.clearRating(movie.id),
                ),
                child: Text(l10n.detailClearRating),
              ),
          ],
        ),
      ],
    );
  }
}

/// Fila de una película vista en Mi perfil: puntuación editable y quitar.
class WatchedRatingRow extends ConsumerWidget {
  const WatchedRatingRow({super.key, required this.item});

  final WatchedMovie item;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final controller = ref.read(watchedControllerProvider.notifier);
    final movie = Movie(
      id: item.tmdbMovieId,
      title: item.title,
      posterPath: item.posterPath,
    );
    return Wrap(
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        StarRating(
          keyPrefix: 'watched_${item.tmdbMovieId}_star',
          size: 22,
          rating: item.rating,
          onChanged: (stars) =>
              runWatchedChange(context, () => controller.rate(movie, stars)),
        ),
        if (item.rating != null)
          TextButton(
            key: Key('watched_${item.tmdbMovieId}_clear_rating'),
            onPressed: () => runWatchedChange(
              context,
              () => controller.clearRating(item.tmdbMovieId),
            ),
            child: Text(l10n.detailClearRating),
          ),
      ],
    );
  }
}
