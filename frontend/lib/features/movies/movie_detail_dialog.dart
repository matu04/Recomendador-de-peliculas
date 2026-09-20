import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/inline_message.dart';
import '../../core/widgets/poster_image.dart';
import '../../core/widgets/toggle_action_button.dart';
import '../../l10n/app_localizations.dart';
import '../favorites/favorites_controller.dart';
import '../interests/interest_toggle_button.dart';
import '../recommendations/recommendation.dart';
import '../recommendations/recommendation_controller.dart';
import '../recommendations/recommendation_reasoning.dart';
import '../watched/watched_controls.dart';
import 'movie.dart';
import 'movie_detail.dart';
import 'movies_repository.dart';

/// Abre la ficha de una película: diálogo centrado en pantallas anchas y
/// pantalla completa en móvil. [reasoning] se pasa solo cuando la película viene
/// de una recomendación: es la única vez que se muestra una explicación
/// personalizada.
Future<void> showMovieDetailDialog(
  BuildContext context, {
  required int movieId,
  required String title,
  String? posterPath,
  ReasoningSource? reasoning,
}) {
  final view = MovieDetailView(
    movieId: movieId,
    title: title,
    posterPath: posterPath,
    reasoning: reasoning,
  );
  final size = MediaQuery.sizeOf(context);
  return showDialog<void>(
    context: context,
    builder: (_) => size.width < AppBreakpoints.wide
        ? Dialog.fullscreen(child: view)
        : Dialog(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxWidth: 860,
                maxHeight: size.height * 0.9,
              ),
              child: view,
            ),
          ),
  );
}

class MovieDetailView extends ConsumerWidget {
  const MovieDetailView({
    super.key,
    required this.movieId,
    required this.title,
    this.posterPath,
    this.reasoning,
  });

  final int movieId;
  final String title;
  final String? posterPath;
  final ReasoningSource? reasoning;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final language = Localizations.localeOf(context).languageCode;
    final detail = ref.watch(movieDetailProvider((movieId, language)));

    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Align(
          alignment: Alignment.centerRight,
          child: IconButton(
            key: const Key('detail_close_button'),
            tooltip: l10n.detailClose,
            icon: const Icon(Icons.close),
            onPressed: () => Navigator.of(context).pop(),
          ),
        ),
        Flexible(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(
              AppSpacing.xl,
              0,
              AppSpacing.xl,
              AppSpacing.xl,
            ),
            child: detail.when(
              loading: () => _Layout(
                movieId: movieId,
                title: title,
                posterPath: posterPath,
                reasoning: reasoning,
                body: const Padding(
                  padding: EdgeInsets.all(AppSpacing.xl),
                  child: Center(child: CircularProgressIndicator()),
                ),
              ),
              error: (_, _) => _Layout(
                movieId: movieId,
                title: title,
                posterPath: posterPath,
                reasoning: reasoning,
                body: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    InlineMessage(
                      l10n.detailLoadError,
                      key: const Key('detail_error'),
                    ),
                    const SizedBox(height: AppSpacing.md),
                    OutlinedButton(
                      onPressed: () => ref.invalidate(
                        movieDetailProvider((movieId, language)),
                      ),
                      child: Text(l10n.retryButton),
                    ),
                  ],
                ),
              ),
              data: (movie) => _Layout(
                movieId: movieId,
                title: movie.title,
                posterPath: movie.posterPath ?? posterPath,
                reasoning: reasoning,
                meta: _DetailMeta(detail: movie),
                body: _DetailBody(detail: movie),
              ),
            ),
          ),
        ),
      ],
    );
  }
}

/// Estructura común: póster a un lado (o arriba en móvil) y la información al otro.
class _Layout extends ConsumerWidget {
  const _Layout({
    required this.movieId,
    required this.title,
    required this.posterPath,
    required this.reasoning,
    required this.body,
    this.meta,
  });

  final int movieId;
  final String title;
  final String? posterPath;
  final ReasoningSource? reasoning;
  final Widget body;

  /// Año, duración y géneros: van justo bajo el título, antes de la sinopsis.
  final Widget? meta;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final favorites = ref.watch(favoritesControllerProvider).value ?? const [];
    final isFavorite = favorites.any((f) => f.tmdbMovieId == movieId);

    final movie = Movie(id: movieId, title: title, posterPath: posterPath);
    final info = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(title, key: const Key('detail_title'), style: text.headlineMedium),
        if (meta != null) ...[const SizedBox(height: AppSpacing.md), meta!],
        if (reasoning != null) ...[
          const SizedBox(height: AppSpacing.lg),
          Container(
            width: double.infinity,
            padding: const EdgeInsets.all(AppSpacing.lg),
            decoration: BoxDecoration(
              color: AppColors.background.withValues(alpha: 0.6),
              borderRadius: BorderRadius.circular(AppRadius.md),
              border: const Border(
                left: BorderSide(color: AppColors.accent, width: 3),
              ),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  l10n.recoWhyTitle,
                  style: text.titleSmall?.copyWith(color: AppColors.accent),
                ),
                const SizedBox(height: AppSpacing.xs),
                RecommendationReasoning(
                  source: reasoning!,
                  textKey: const Key('detail_reasoning'),
                ),
                // Desde el historial: repetir los criterios de ESA solicitud.
                if (reasoning!.repeatParams != null) ...[
                  const SizedBox(height: AppSpacing.md),
                  OutlinedButton.icon(
                    key: const Key('detail_repeat_criteria_button'),
                    icon: const Icon(Icons.refresh_rounded, size: 20),
                    label: Text(l10n.recoRepeatFromHistory),
                    onPressed: () {
                      final params = reasoning!.repeatParams!;
                      final controller = ref.read(
                        recommendationControllerProvider.notifier,
                      );
                      final router = GoRouter.of(context);
                      Navigator.of(context).pop();
                      router.go('/home');
                      controller.repeat(params);
                    },
                  ),
                ],
              ],
            ),
          ),
        ],
        const SizedBox(height: AppSpacing.lg),
        body,
        const SizedBox(height: AppSpacing.xl),
        // Tus acciones sobre la película, agrupadas y con su estado visible.
        Container(
          width: double.infinity,
          padding: const EdgeInsets.all(AppSpacing.lg),
          decoration: BoxDecoration(
            color: AppColors.background.withValues(alpha: 0.5),
            borderRadius: BorderRadius.circular(AppRadius.md),
            border: Border.all(color: AppColors.border),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Wrap(
                spacing: AppSpacing.md,
                runSpacing: AppSpacing.md,
                children: [
                  ToggleActionButton(
                    key: const Key('detail_favorite_button'),
                    icon: Icons.favorite_border_rounded,
                    selectedIcon: Icons.favorite_rounded,
                    selected: isFavorite,
                    label: isFavorite
                        ? l10n.detailRemoveFavorite
                        : l10n.detailAddFavorite,
                    onPressed: () async {
                      final controller = ref.read(
                        favoritesControllerProvider.notifier,
                      );
                      final messenger = ScaffoldMessenger.of(context);
                      try {
                        await (isFavorite
                            ? controller.remove(movieId)
                            : controller.add(movie));
                      } on Object {
                        messenger.showSnackBar(
                          SnackBar(content: Text(l10n.favoriteChangeError)),
                        );
                      }
                    },
                  ),
                  WatchedToggleButton(movie: movie),
                  InterestToggleButton(movie: movie),
                ],
              ),
              const SizedBox(height: AppSpacing.lg),
              RatingControl(movie: movie),
            ],
          ),
        ),
      ],
    );

    return LayoutBuilder(
      builder: (context, constraints) {
        final poster = SizedBox(
          width: 240,
          child: PosterImage(
            movieId: movieId,
            posterPath: posterPath,
            size: PosterSize.w500,
            elevated: true,
            border: const BorderSide(color: AppColors.border),
          ),
        );
        if (constraints.maxWidth < 560) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Center(child: poster),
              const SizedBox(height: AppSpacing.xl),
              info,
            ],
          );
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            poster,
            const SizedBox(width: AppSpacing.xl),
            Expanded(child: info),
          ],
        );
      },
    );
  }
}

/// Año, duración y géneros de la película.
class _DetailMeta extends StatelessWidget {
  const _DetailMeta({required this.detail});

  final MovieDetail detail;

  String? _runtime(AppLocalizations l10n) {
    if (detail.runtime <= 0) return null;
    final hours = detail.runtime ~/ 60;
    final minutes = detail.runtime % 60;
    return hours == 0
        ? l10n.detailRuntimeShort(minutes)
        : l10n.detailRuntime(hours, minutes);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final meta = [?detail.year, ?_runtime(l10n)].join(' · ');

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (meta.isNotEmpty)
          Text(
            meta,
            key: const Key('detail_meta'),
            style: text.bodyLarge?.copyWith(color: AppColors.textSecondary),
          ),
        if (detail.genres.isNotEmpty) ...[
          const SizedBox(height: AppSpacing.md),
          Wrap(
            spacing: AppSpacing.sm,
            runSpacing: AppSpacing.sm,
            children: [
              for (final g in detail.genres) Chip(label: Text(g.name)),
            ],
          ),
        ],
      ],
    );
  }
}

/// Sinopsis y acceso al tráiler oficial (o el aviso de que no hay).
class _DetailBody extends StatelessWidget {
  const _DetailBody({required this.detail});

  final MovieDetail detail;

  Future<void> _open(Uri uri) =>
      launchUrl(uri, mode: LaunchMode.externalApplication);

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final key = detail.trailerKey;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(l10n.detailOverviewTitle, style: text.titleMedium),
        const SizedBox(height: AppSpacing.xs),
        Text(
          detail.overview.isEmpty ? l10n.detailNoOverview : detail.overview,
          key: const Key('detail_overview'),
          style: text.bodyLarge,
        ),
        const SizedBox(height: AppSpacing.lg),
        if (key != null)
          FilledButton.icon(
            key: const Key('trailer_button'),
            icon: const Icon(Icons.play_arrow_rounded),
            label: Text(l10n.detailTrailerButton),
            onPressed: () =>
                _open(Uri.https('www.youtube.com', '/watch', {'v': key})),
          )
        else
          Wrap(
            crossAxisAlignment: WrapCrossAlignment.center,
            spacing: AppSpacing.md,
            children: [
              Text(
                l10n.detailTrailerUnavailable,
                key: const Key('trailer_unavailable'),
                style: text.bodyMedium?.copyWith(
                  color: AppColors.textSecondary,
                ),
              ),
              TextButton(
                key: const Key('trailer_search_button'),
                onPressed: () => _open(
                  Uri.https('www.youtube.com', '/results', {
                    'search_query': '${detail.title} trailer',
                  }),
                ),
                child: Text(l10n.detailSearchTrailer),
              ),
            ],
          ),
      ],
    );
  }
}
