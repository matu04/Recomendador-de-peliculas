import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/inline_message.dart';
import '../../core/widgets/poster_image.dart';
import '../../core/widgets/pagination_bar.dart';
import '../../core/widgets/poster_carousel.dart';
import '../../core/widgets/section_header.dart';
import '../../l10n/app_localizations.dart';
import '../favorites/favorites_controller.dart';
import '../interests/interests_controller.dart';
import '../movies/movie.dart';
import '../movies/movie_detail_dialog.dart';
import '../movies/localized_title.dart';
import '../movies/movies_repository.dart';
import '../preferences/preferences.dart';
import '../preferences/preferences_repository.dart';
import '../recommendations/feedback_buttons.dart';
import '../recommendations/recommendation.dart';
import '../recommendations/recommendations_repository.dart';
import '../recommendations/status_pill.dart';
import '../watched/watched_controller.dart';
import 'add_favorites_dialog.dart';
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
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        InlineMessage(message, key: errorKey),
        const SizedBox(height: AppSpacing.sm),
        TextButton(onPressed: onRetry, child: Text(l10n.retryButton)),
      ],
    );
  }
}

/// Estado vacío de una sección: texto sobrio, sin decoración.
class _EmptyText extends StatelessWidget {
  const _EmptyText(this.message, {super.key});

  final String message;

  @override
  Widget build(BuildContext context) {
    return Text(
      message,
      style: Theme.of(context).textTheme.bodyMedium
          ?.copyWith(color: AppColors.textSecondary),
    );
  }
}

/// Cantidad de elementos de una sección, junto a su título.
class _CountBadge extends StatelessWidget {
  const _CountBadge(this.count);

  final int count;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(
        horizontal: AppSpacing.md,
        vertical: AppSpacing.xs,
      ),
      decoration: BoxDecoration(
        color: AppColors.background,
        borderRadius: BorderRadius.circular(AppRadius.pill),
        border: Border.all(color: AppColors.border),
      ),
      child: Text(
        '$count',
        style: Theme.of(context).textTheme.labelLarge
            ?.copyWith(color: AppColors.textSecondary),
      ),
    );
  }
}

/// Fila de película con póster, título, información y una acción a la derecha.
/// Se usa en vistas, "Me interesa" e historial. El título se muestra en el idioma
/// de la interfaz; [savedTitle] es el guardado y sirve de respaldo. Tocar la fila
/// abre la ficha, salvo que [movieId] sea nulo (una solicitud sin película).
class _MovieRow extends ConsumerWidget {
  const _MovieRow({
    required this.rowKey,
    required this.savedTitle,
    required this.posterPath,
    required this.details,
    this.movieId,
    this.reasoning,
    this.trailing,
  });

  final Key rowKey;
  final int? movieId;
  final String savedTitle;
  final String? posterPath;
  final ReasoningSource? reasoning;
  final Widget details;
  final Widget? trailing;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final id = movieId;
    final title = id == null
        ? savedTitle
        : localizedTitle(context, ref, movieId: id, savedTitle: savedTitle);
    return InkWell(
      key: rowKey,
      onTap: id == null
          ? null
          : () => showMovieDetailDialog(
              context,
              movieId: id,
              title: title,
              posterPath: posterPath,
              reasoning: reasoning,
            ),
      borderRadius: BorderRadius.circular(AppRadius.md),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: AppSpacing.sm),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SizedBox(
              width: 56,
              child: PosterImage(
                movieId: id,
                posterPath: posterPath,
                size: PosterSize.w185,
                radius: AppRadius.sm,
              ),
            ),
            const SizedBox(width: AppSpacing.lg),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    title,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                  const SizedBox(height: AppSpacing.xs),
                  details,
                ],
              ),
            ),
            ?trailing,
          ],
        ),
      ),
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
      return _EmptyText(
        l10n.profileNoPreferences,
        key: const Key('no_preferences'),
      );
    }

    Widget group(String title, List<String> items, {required bool avoid}) =>
        items.isEmpty
        ? const SizedBox.shrink()
        : Padding(
            padding: const EdgeInsets.only(bottom: AppSpacing.lg),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: text.titleSmall),
                const SizedBox(height: AppSpacing.sm),
                Wrap(
                  spacing: AppSpacing.sm,
                  runSpacing: AppSpacing.sm,
                  children: [
                    for (final n in items) _GenreTag(name: n, avoid: avoid),
                  ],
                ),
              ],
            ),
          );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        group(l10n.profilePreferredGenres, liked, avoid: false),
        group(l10n.profileAvoidedGenres, avoided, avoid: true),
        if (description.isNotEmpty) ...[
          Text(l10n.profileDescriptionTitle, style: text.titleSmall),
          const SizedBox(height: AppSpacing.xs),
          Text(
            description,
            key: const Key('profile_description'),
            style: text.bodyLarge?.copyWith(color: AppColors.textSecondary),
          ),
        ],
      ],
    );
  }
}

/// Género en el perfil: naranja los que gustan, naranja tostado con icono de
/// prohibido los que se evitan (misma lógica visual que en el onboarding).
class _GenreTag extends StatelessWidget {
  const _GenreTag({required this.name, required this.avoid});

  final String name;
  final bool avoid;

  @override
  Widget build(BuildContext context) {
    final tone = avoid ? AppColors.accentDeep : AppColors.accent;
    return Chip(
      label: Text(name),
      avatar: avoid
          ? const Icon(Icons.block_rounded, size: 16, color: AppColors.cream)
          : null,
      color: WidgetStatePropertyAll(
        tone.withValues(alpha: avoid ? 0.28 : 0.16),
      ),
      side: BorderSide(color: tone.withValues(alpha: 0.8)),
    );
  }
}

/// Películas favoritas en un carrusel horizontal de pósters: tocar abre la ficha,
/// el corazón de la esquina la quita y "Agregar favoritas" abre la búsqueda. No
/// hay tope de favoritas: la colección puede crecer todo lo que el usuario quiera.
class FavoritesSection extends ConsumerWidget {
  const FavoritesSection({super.key});

  static const _itemWidth = 132.0;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final favorites = ref.watch(favoritesControllerProvider);
    final narrow = MediaQuery.sizeOf(context).width < 520;

    return AppCard(
      key: const Key('profile_favorites'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: l10n.profileFavoritesTitle,
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (favorites.hasValue) ...[
                  _CountBadge(favorites.requireValue.length),
                  const SizedBox(width: AppSpacing.sm),
                ],
                if (narrow)
                  IconButton.outlined(
                    key: const Key('add_favorites_button'),
                    tooltip: l10n.profileAddFavorites,
                    icon: const Icon(Icons.add_rounded),
                    onPressed: () => showAddFavoritesDialog(context),
                  )
                else
                  OutlinedButton.icon(
                    key: const Key('add_favorites_button'),
                    icon: const Icon(Icons.add_rounded, size: 18),
                    label: Text(l10n.profileAddFavorites),
                    style: OutlinedButton.styleFrom(
                      minimumSize: const Size(0, 40),
                    ),
                    onPressed: () => showAddFavoritesDialog(context),
                  ),
              ],
            ),
          ),
          favorites.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              message: l10n.profileLoadError,
              onRetry: () => ref.invalidate(favoritesControllerProvider),
            ),
            data: (items) => items.isEmpty
                ? _EmptyText(
                    l10n.profileNoFavorites,
                    key: const Key('no_favorites'),
                  )
                : PosterCarousel(
                    itemCount: items.length,
                    itemWidth: _itemWidth,
                    itemBuilder: (context, index) {
                      final f = items[index];
                      final title = localizedTitle(
                        context,
                        ref,
                        movieId: f.tmdbMovieId,
                        savedTitle: f.title,
                      );
                      return Stack(
                        children: [
                          InkWell(
                            key: Key('profile_favorite_${f.tmdbMovieId}'),
                            borderRadius: BorderRadius.circular(AppRadius.md),
                            onTap: () => showMovieDetailDialog(
                              context,
                              movieId: f.tmdbMovieId,
                              title: title,
                              posterPath: f.posterPath,
                            ),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                PosterImage(
                                  movieId: f.tmdbMovieId,
                                  posterPath: f.posterPath,
                                  size: PosterSize.w342,
                                  border: const BorderSide(
                                    color: AppColors.border,
                                  ),
                                ),
                                const SizedBox(height: AppSpacing.sm),
                                Text(
                                  title,
                                  maxLines: 2,
                                  overflow: TextOverflow.ellipsis,
                                  style: text.titleSmall,
                                ),
                              ],
                            ),
                          ),
                          Positioned(
                            top: AppSpacing.xs,
                            right: AppSpacing.xs,
                            child: IconButton(
                              key: Key('remove_favorite_${f.tmdbMovieId}'),
                              tooltip: l10n.removeFavoriteTooltip,
                              visualDensity: VisualDensity.compact,
                              style: IconButton.styleFrom(
                                backgroundColor: AppColors.background
                                    .withValues(alpha: 0.85),
                              ),
                              icon: const Icon(
                                Icons.favorite_rounded,
                                size: 20,
                                color: AppColors.accent,
                              ),
                              onPressed: () async {
                                final messenger = ScaffoldMessenger.of(context);
                                try {
                                  await ref
                                      .read(
                                        favoritesControllerProvider.notifier,
                                      )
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
                      );
                    },
                  ),
          ),
        ],
      ),
    );
  }
}

/// Elementos por página de cada sección paginada.
const watchedPageSize = 5;
const interestsPageSize = 5;
const historyPageSize = 8;

/// Orden estable de una colección: la más reciente primero según la fecha en que
/// se agregó y, si empatan, por ID de TMDB. No depende de cambios posteriores
/// (puntuar, editar), así ningún elemento salta de página.
List<T> _stableOrder<T>(
  List<T> items,
  DateTime? Function(T) createdAt,
  int Function(T) id,
) {
  final epoch = DateTime.fromMillisecondsSinceEpoch(0);
  return [...items]..sort((a, b) {
    final byDate = (createdAt(b) ?? epoch).compareTo(createdAt(a) ?? epoch);
    return byDate != 0 ? byDate : id(b).compareTo(id(a));
  });
}

/// Películas vistas con su puntuación, editable desde aquí, de a
/// [watchedPageSize] por página. Quitar de vistas avisa antes si la película
/// tiene puntuación, porque se elimina con ella.
class WatchedSection extends ConsumerStatefulWidget {
  const WatchedSection({super.key});

  @override
  ConsumerState<WatchedSection> createState() => _WatchedSectionState();
}

class _WatchedSectionState extends ConsumerState<WatchedSection> {
  int _page = 1;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final watched = ref.watch(watchedControllerProvider);

    return AppCard(
      key: const Key('profile_watched'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: l10n.profileWatchedTitle,
            trailing: watched.hasValue
                ? _CountBadge(watched.requireValue.length)
                : null,
          ),
          watched.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              errorKey: const Key('watched_error'),
              message: l10n.profileLoadError,
              onRetry: () => ref.invalidate(watchedControllerProvider),
            ),
            data: (all) {
              if (all.isEmpty) {
                return _EmptyText(
                  l10n.profileWatchedEmpty,
                  key: const Key('no_watched'),
                );
              }
              final ordered = _stableOrder(
                all,
                (w) => w.createdAt,
                (w) => w.tmdbMovieId,
              );
              final pages = pageCount(ordered.length, watchedPageSize);
              final page = _page.clamp(1, pages);
              return Column(
                children: [
                  for (final (index, w) in pageOf(
                    ordered,
                    page,
                    watchedPageSize,
                  ).indexed) ...[
                    if (index > 0) const Divider(),
                    _MovieRow(
                      rowKey: Key('profile_watched_${w.tmdbMovieId}'),
                      movieId: w.tmdbMovieId,
                      savedTitle: w.title,
                      posterPath: w.posterPath,
                      details: WatchedRatingRow(item: w),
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
                  PaginationBar(
                    keyPrefix: 'watched_pagination',
                    current: page,
                    totalPages: pages,
                    onChanged: (p) => setState(() => _page = p),
                  ),
                ],
              );
            },
          ),
        ],
      ),
    );
  }
}

/// Películas que le interesan al usuario (las que quiere ver), de a
/// [interestsPageSize] por página. Incluye las que marcó desde la ficha y las
/// que marcó "Me interesa" en una recomendación.
class InterestsSection extends ConsumerStatefulWidget {
  const InterestsSection({super.key});

  @override
  ConsumerState<InterestsSection> createState() => _InterestsSectionState();
}

class _InterestsSectionState extends ConsumerState<InterestsSection> {
  int _page = 1;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final interests = ref.watch(interestsControllerProvider);

    return AppCard(
      key: const Key('profile_interests'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: l10n.profileInterestsTitle,
            trailing: interests.hasValue
                ? _CountBadge(interests.requireValue.length)
                : null,
          ),
          interests.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              errorKey: const Key('interests_error'),
              message: l10n.profileLoadError,
              onRetry: () => ref.invalidate(interestsControllerProvider),
            ),
            data: (all) {
              if (all.isEmpty) {
                return _EmptyText(
                  l10n.profileInterestsEmpty,
                  key: const Key('no_interests'),
                );
              }
              final ordered = _stableOrder(
                all,
                (i) => i.createdAt,
                (i) => i.tmdbMovieId,
              );
              final pages = pageCount(ordered.length, interestsPageSize);
              final page = _page.clamp(1, pages);
              return Column(
                children: [
                  for (final (index, item) in pageOf(
                    ordered,
                    page,
                    interestsPageSize,
                  ).indexed) ...[
                    if (index > 0) const Divider(),
                    _MovieRow(
                      rowKey: Key('profile_interest_${item.tmdbMovieId}'),
                      movieId: item.tmdbMovieId,
                      savedTitle: item.title,
                      posterPath: item.posterPath,
                      details: const SizedBox.shrink(),
                      trailing: IconButton(
                        key: Key('remove_interest_${item.tmdbMovieId}'),
                        tooltip: l10n.removeInterestTooltip,
                        icon: const Icon(
                          Icons.bookmark_rounded,
                          color: AppColors.link,
                        ),
                        onPressed: () async {
                          final messenger = ScaffoldMessenger.of(context);
                          try {
                            await ref
                                .read(interestsControllerProvider.notifier)
                                .remove(item.tmdbMovieId);
                          } on Object {
                            messenger.showSnackBar(
                              SnackBar(content: Text(l10n.favoriteChangeError)),
                            );
                          }
                        },
                      ),
                    ),
                  ],
                  PaginationBar(
                    keyPrefix: 'interests_pagination',
                    current: page,
                    totalPages: pages,
                    onChanged: (p) => setState(() => _page = p),
                  ),
                ],
              );
            },
          ),
        ],
      ),
    );
  }
}

/// Historial de recomendaciones: la más reciente primero, [historyPageSize] por
/// página. Las completadas abren su ficha con la explicación.
class HistorySection extends ConsumerStatefulWidget {
  const HistorySection({super.key});

  @override
  ConsumerState<HistorySection> createState() => _HistorySectionState();
}

class _HistorySectionState extends ConsumerState<HistorySection> {
  int _page = 1;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final history = ref.watch(recommendationHistoryProvider);
    final locale = Localizations.localeOf(context).toString();
    final date = DateFormat.yMMMd(locale).add_Hm();

    return AppCard(
      key: const Key('profile_history'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SectionHeader(
            title: l10n.profileHistoryTitle,
            trailing: history.hasValue
                ? _CountBadge(history.requireValue.length)
                : null,
          ),
          history.when(
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => _SectionError(
              errorKey: const Key('history_error'),
              message: l10n.profileHistoryError,
              onRetry: () => ref.invalidate(recommendationHistoryProvider),
            ),
            data: (items) {
              if (items.isEmpty) {
                return _EmptyText(
                  l10n.profileHistoryEmpty,
                  key: const Key('history_empty'),
                );
              }
              final pages = pageCount(items.length, historyPageSize);
              final page = _page.clamp(1, pages);
              return Column(
                children: [
                  for (final (index, item) in pageOf(
                    items,
                    page,
                    historyPageSize,
                  ).indexed) ...[
                    if (index > 0) const Divider(),
                    _HistoryTile(
                      item: item,
                      dateLabel: date.format(item.createdAt.toLocal()),
                    ),
                  ],
                  PaginationBar(
                    keyPrefix: 'history_pagination',
                    current: page,
                    totalPages: pages,
                    onChanged: (p) => setState(() => _page = p),
                  ),
                ],
              );
            },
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
    return _MovieRow(
      rowKey: Key('history_${item.requestId}'),
      movieId: movie?.tmdbMovieId,
      savedTitle: movie?.title ?? _statusText(l10n, item.status),
      posterPath: movie?.posterPath,
      reasoning: movie == null
          ? null
          : ReasoningSource(
              requestId: item.requestId,
              movie: movie,
              repeatParams: item.params,
            ),
      details: Wrap(
        spacing: AppSpacing.sm,
        runSpacing: AppSpacing.xs,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          RecommendationStatusPill(status: item.status),
          Text(dateLabel, style: Theme.of(context).textTheme.bodySmall),
        ],
      ),
      trailing: movie == null
          ? null
          : FeedbackButtons(
              requestId: item.requestId,
              feedback: item.feedback,
              compact: true,
            ),
    );
  }

  String _statusText(AppLocalizations l10n, RecommendationStatus status) =>
      switch (status) {
        RecommendationStatus.pending => l10n.statusPending,
        RecommendationStatus.processing => l10n.statusProcessing,
        RecommendationStatus.retrying => l10n.statusRetrying,
        RecommendationStatus.completed => l10n.recoResultTitle,
        RecommendationStatus.failed => l10n.recoFailedTitle,
      };
}
