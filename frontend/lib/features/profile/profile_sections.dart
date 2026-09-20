import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/poster_image.dart';
import '../../core/widgets/section_header.dart';
import '../../l10n/app_localizations.dart';
import '../favorites/favorites_controller.dart';
import '../movies/movie.dart';
import '../movies/movie_detail_dialog.dart';
import '../movies/movies_repository.dart';
import '../preferences/preferences.dart';
import '../preferences/preferences_repository.dart';
import '../recommendations/feedback_buttons.dart';
import '../recommendations/recommendation.dart';
import '../recommendations/recommendations_repository.dart';
import '../recommendations/status_pill.dart';
import '../watched/watched_controller.dart';
import '../watched/watched_controls.dart';

/// Mensaje de sección que no pudo cargarse, con reintento.
class _SectionError extends StatelessWidget {
  const _SectionError({
    required this.message,
    required this.onRetry,
    this.errorKey,
  });

  final String message;
  final VoidCallback onRetry;
  final Key? errorKey;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Row(
      children: [
        Expanded(child: Text(message, key: errorKey)),
        TextButton(onPressed: onRetry, child: Text(l10n.retryButton)),
      ],
    );
  }
}

/// Preferencias de cine (géneros y descripción), con acceso a editarlas.
class PreferencesSection extends ConsumerWidget {
  const PreferencesSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final language = Localizations.localeOf(context).languageCode;
    final prefs = ref.watch(preferencesProvider);
    final genres = ref.watch(genresProvider(language));

    return AppCard(
      key: const Key('profile_preferences'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: l10n.profilePreferencesTitle,
            trailing: TextButton.icon(
              key: const Key('edit_preferences_button'),
              onPressed: () => context.go('/onboarding?edit=preferences'),
              icon: const Icon(Icons.edit_outlined, size: 18),
              label: Text(l10n.profileEdit),
            ),
          ),
          if (prefs.hasError || genres.hasError)
            _SectionError(
              message: l10n.profileLoadError,
              onRetry: () {
                ref.invalidate(preferencesProvider);
                ref.invalidate(genresProvider(language));
              },
            )
          else if (!prefs.hasValue || !genres.hasValue)
            const LinearProgressIndicator()
          else
            _PreferencesBody(
              prefs: prefs.requireValue,
              genres: genres.requireValue,
              text: text,
            ),
        ],
      ),
    );
  }
}

class _PreferencesBody extends StatelessWidget {
  const _PreferencesBody({
    required this.prefs,
    required this.genres,
    required this.text,
  });

  final Preferences prefs;
  final List<Genre> genres;
  final TextTheme text;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final names = {for (final g in genres) g.id: g.name};
    List<String> namesOf(Set<int> ids) => [for (final id in ids) ?names[id]];
    final liked = namesOf(prefs.favoriteGenreIds);
    final avoided = namesOf(prefs.avoidedGenreIds);
    final description = prefs.tasteDescription.trim();

    if (liked.isEmpty && avoided.isEmpty && description.isEmpty) {
      return Text(
        l10n.profileNoPreferences,
        key: const Key('no_preferences'),
        style: text.bodyMedium?.copyWith(color: AppColors.textSecondary),
      );
    }

    Widget group(String title, List<String> items) => items.isEmpty
        ? const SizedBox.shrink()
        : Padding(
            padding: const EdgeInsets.only(bottom: AppSpacing.md),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: text.titleSmall),
                const SizedBox(height: AppSpacing.sm),
                Wrap(
                  spacing: AppSpacing.sm,
                  runSpacing: AppSpacing.sm,
                  children: [for (final n in items) Chip(label: Text(n))],
                ),
              ],
            ),
          );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        group(l10n.profilePreferredGenres, liked),
        group(l10n.profileAvoidedGenres, avoided),
        if (description.isNotEmpty) ...[
          Text(l10n.profileDescriptionTitle, style: text.titleSmall),
          const SizedBox(height: AppSpacing.xs),
          Text(description, key: const Key('profile_description')),
        ],
      ],
    );
  }
}

/// Películas favoritas, con la posibilidad de quitarlas y abrir su ficha.
class FavoritesSection extends ConsumerWidget {
  const FavoritesSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final favorites = ref.watch(favoritesControllerProvider);

    return AppCard(
      key: const Key('profile_favorites'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(title: l10n.profileFavoritesTitle),
          favorites.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              message: l10n.profileLoadError,
              onRetry: () => ref.invalidate(favoritesControllerProvider),
            ),
            data: (items) => items.isEmpty
                ? Text(l10n.profileNoFavorites, key: const Key('no_favorites'))
                : Column(
                    children: [
                      for (final f in items)
                        ListTile(
                          key: Key('profile_favorite_${f.tmdbMovieId}'),
                          contentPadding: EdgeInsets.zero,
                          leading: SizedBox(
                            width: 36,
                            child: PosterImage(
                              posterPath: f.posterPath,
                              size: PosterSize.w185,
                              radius: AppRadius.sm,
                            ),
                          ),
                          title: Text(
                            f.title,
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                          ),
                          onTap: () => showMovieDetailDialog(
                            context,
                            movieId: f.tmdbMovieId,
                            title: f.title,
                            posterPath: f.posterPath,
                          ),
                          trailing: IconButton(
                            key: Key('remove_favorite_${f.tmdbMovieId}'),
                            tooltip: l10n.removeFavoriteTooltip,
                            icon: const Icon(
                              Icons.favorite,
                              color: AppColors.primary,
                            ),
                            onPressed: () async {
                              final messenger = ScaffoldMessenger.of(context);
                              try {
                                await ref
                                    .read(favoritesControllerProvider.notifier)
                                    .remove(f.tmdbMovieId);
                              } on Object {
                                messenger.showSnackBar(
                                  SnackBar(
                                    content: Text(l10n.favoriteChangeError),
                                  ),
                                );
                              }
                            },
                          ),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }
}

/// Películas vistas con su puntuación, editable desde aquí. Quitar de vistas
/// avisa antes si la película tiene puntuación, porque se elimina con ella.
class WatchedSection extends ConsumerWidget {
  const WatchedSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final watched = ref.watch(watchedControllerProvider);

    return AppCard(
      key: const Key('profile_watched'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(title: l10n.profileWatchedTitle),
          watched.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              errorKey: const Key('watched_error'),
              message: l10n.profileLoadError,
              onRetry: () => ref.invalidate(watchedControllerProvider),
            ),
            data: (items) => items.isEmpty
                ? Text(l10n.profileWatchedEmpty, key: const Key('no_watched'))
                : Column(
                    children: [
                      for (final w in items)
                        ListTile(
                          key: Key('profile_watched_${w.tmdbMovieId}'),
                          contentPadding: EdgeInsets.zero,
                          leading: SizedBox(
                            width: 36,
                            child: PosterImage(
                              posterPath: w.posterPath,
                              size: PosterSize.w185,
                              radius: AppRadius.sm,
                            ),
                          ),
                          title: Text(
                            w.title,
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                          ),
                          subtitle: WatchedRatingRow(item: w),
                          onTap: () => showMovieDetailDialog(
                            context,
                            movieId: w.tmdbMovieId,
                            title: w.title,
                            posterPath: w.posterPath,
                          ),
                          trailing: IconButton(
                            key: Key('remove_watched_${w.tmdbMovieId}'),
                            tooltip: l10n.detailRemoveWatched,
                            icon: const Icon(Icons.visibility_off_outlined),
                            onPressed: () => confirmAndUnwatch(
                              context,
                              ref,
                              movieId: w.tmdbMovieId,
                              hasRating: w.rating != null,
                            ),
                          ),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }
}

/// Historial de recomendaciones: la más reciente primero. Las completadas abren
/// su ficha con la explicación.
class HistorySection extends ConsumerWidget {
  const HistorySection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final history = ref.watch(recommendationHistoryProvider);
    final locale = Localizations.localeOf(context).toString();
    final date = DateFormat.yMMMd(locale).add_Hm();

    return AppCard(
      key: const Key('profile_history'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(title: l10n.profileHistoryTitle),
          history.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              errorKey: const Key('history_error'),
              message: l10n.profileHistoryError,
              onRetry: () => ref.invalidate(recommendationHistoryProvider),
            ),
            data: (items) => items.isEmpty
                ? Text(
                    l10n.profileHistoryEmpty,
                    key: const Key('history_empty'),
                  )
                : Column(
                    children: [
                      for (final item in items)
                        _HistoryTile(
                          item: item,
                          dateLabel: date.format(item.createdAt.toLocal()),
                        ),
                    ],
                  ),
          ),
        ],
      ),
    );
  }
}

class _HistoryTile extends StatelessWidget {
  const _HistoryTile({required this.item, required this.dateLabel});

  final RecommendationRequest item;
  final String dateLabel;

  @override
  Widget build(BuildContext context) {
    final movie = item.recommendation;
    final l10n = AppLocalizations.of(context);
    return ListTile(
      key: Key('history_${item.requestId}'),
      contentPadding: EdgeInsets.zero,
      leading: SizedBox(
        width: 36,
        child: PosterImage(
          posterPath: movie?.posterPath,
          size: PosterSize.w185,
          radius: AppRadius.sm,
        ),
      ),
      title: Text(
        movie?.title ?? _statusText(l10n, item.status),
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
      ),
      subtitle: Padding(
        padding: const EdgeInsets.only(top: AppSpacing.xs),
        child: Wrap(
          spacing: AppSpacing.sm,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            RecommendationStatusPill(status: item.status),
            Text(dateLabel, style: Theme.of(context).textTheme.bodySmall),
          ],
        ),
      ),
      trailing: movie == null
          ? null
          : FeedbackButtons(
              requestId: item.requestId,
              feedback: item.feedback,
              compact: true,
            ),
      onTap: movie == null
          ? null
          : () => showMovieDetailDialog(
              context,
              movieId: movie.tmdbMovieId,
              title: movie.title,
              posterPath: movie.posterPath,
              reasoning: movie.reasoning,
            ),
    );
  }

  String _statusText(AppLocalizations l10n, RecommendationStatus status) =>
      switch (status) {
        RecommendationStatus.pending => l10n.statusPending,
        RecommendationStatus.processing => l10n.statusProcessing,
        RecommendationStatus.retrying => l10n.statusRetrying,
        RecommendationStatus.completed => l10n.statusCompleted,
        RecommendationStatus.failed => l10n.recoFailedTitle,
      };
}
