import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/poster_image.dart';
import '../../l10n/app_localizations.dart';
import '../favorites/favorites_controller.dart';
import '../me/me.dart';
import '../me/me_controller.dart';
import '../movies/movie.dart';
import '../movies/movies_repository.dart';

/// Paso 2: buscar películas en el catálogo y marcar favoritas. Cada cambio se
/// guarda al instante; el contador sale del estado que calcula el backend.
class FavoritesStep extends ConsumerStatefulWidget {
  const FavoritesStep({
    super.key,
    required this.onBack,
    required this.onExplore,
    required this.onFinish,
  });

  final VoidCallback onBack;
  final VoidCallback onExplore;
  final VoidCallback onFinish;

  @override
  ConsumerState<FavoritesStep> createState() => _FavoritesStepState();
}

class _FavoritesStepState extends ConsumerState<FavoritesStep> {
  static const _debounce = Duration(milliseconds: 400);

  final _search = TextEditingController();
  Timer? _timer;
  String _query = '';
  final _busy = <int>{};

  @override
  void dispose() {
    _timer?.cancel();
    _search.dispose();
    super.dispose();
  }

  void _onSearchChanged(String value) {
    _timer?.cancel();
    _timer = Timer(_debounce, () {
      if (mounted) setState(() => _query = value.trim());
    });
  }

  Future<void> _toggle(Movie movie, bool isFavorite) async {
    if (_busy.contains(movie.id)) return;
    final l10n = AppLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final controller = ref.read(favoritesControllerProvider.notifier);
    setState(() => _busy.add(movie.id));
    try {
      await (isFavorite ? controller.remove(movie.id) : controller.add(movie));
    } on Object {
      messenger.showSnackBar(SnackBar(content: Text(l10n.favoriteChangeError)));
    } finally {
      if (mounted) setState(() => _busy.remove(movie.id));
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final me = ref.watch(meControllerProvider).value;
    final favorites = ref.watch(favoritesControllerProvider).value ?? const [];
    final favoriteIds = {for (final f in favorites) f.tmdbMovieId};
    final results = ref.watch(movieSearchProvider(_query));

    return ListView(
      padding: const EdgeInsets.all(AppSpacing.xl),
      children: [
        Text(
          l10n.onboardingStepLabel(2, 2),
          style: text.labelLarge?.copyWith(color: AppColors.primary),
        ),
        const SizedBox(height: AppSpacing.lg),
        AppCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(l10n.favoritesTitle, style: text.titleMedium),
              const SizedBox(height: AppSpacing.md),
              if (me != null) _Progress(me: me),
              if (favorites.isNotEmpty) ...[
                const SizedBox(height: AppSpacing.lg),
                Text(l10n.yourFavorites, style: text.titleSmall),
                const SizedBox(height: AppSpacing.sm),
                Wrap(
                  spacing: AppSpacing.sm,
                  runSpacing: AppSpacing.sm,
                  children: [
                    for (final f in favorites)
                      InputChip(
                        key: Key('favorite_chip_${f.tmdbMovieId}'),
                        label: Text(f.title),
                        deleteButtonTooltipMessage: l10n.removeFavoriteTooltip,
                        onDeleted: _busy.contains(f.tmdbMovieId)
                            ? null
                            : () => _toggle(
                                Movie(id: f.tmdbMovieId, title: f.title),
                                true,
                              ),
                      ),
                  ],
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: AppSpacing.lg),
        AppCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              TextField(
                key: const Key('movie_search_field'),
                controller: _search,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  labelText: l10n.searchLabel,
                  prefixIcon: const Icon(Icons.search),
                ),
              ),
              const SizedBox(height: AppSpacing.lg),
              Text(
                _query.isEmpty
                    ? l10n.searchPopularHeader
                    : l10n.searchResultsHeader,
                style: text.titleSmall,
              ),
              const SizedBox(height: AppSpacing.xs),
              results.when(
                loading: () => const Padding(
                  padding: EdgeInsets.all(AppSpacing.xl),
                  child: Center(child: CircularProgressIndicator()),
                ),
                error: (_, _) => Padding(
                  padding: const EdgeInsets.symmetric(vertical: AppSpacing.lg),
                  child: Text(l10n.searchError, key: const Key('search_error')),
                ),
                data: (movies) => movies.isEmpty
                    ? Padding(
                        padding: const EdgeInsets.symmetric(
                          vertical: AppSpacing.lg,
                        ),
                        child: Text(
                          l10n.searchNoResults,
                          key: const Key('search_empty'),
                        ),
                      )
                    : Column(
                        children: [
                          for (final movie in movies)
                            _MovieTile(
                              movie: movie,
                              isFavorite: favoriteIds.contains(movie.id),
                              busy: _busy.contains(movie.id),
                              onToggle: () => _toggle(
                                movie,
                                favoriteIds.contains(movie.id),
                              ),
                            ),
                        ],
                      ),
              ),
            ],
          ),
        ),
        const SizedBox(height: AppSpacing.xl),
        Row(
          children: [
            OutlinedButton(
              key: const Key('back_button'),
              onPressed: widget.onBack,
              child: Text(l10n.backButton),
            ),
            const Spacer(),
            if (me?.canRequestRecommendation ?? false)
              FilledButton(
                key: const Key('finish_button'),
                onPressed: widget.onFinish,
                child: Text(l10n.continueToHome),
              )
            else
              TextButton(
                key: const Key('explore_button'),
                onPressed: widget.onExplore,
                child: Text(l10n.exploreForNow),
              ),
          ],
        ),
      ],
    );
  }
}

/// Contador visible de favoritas con barra de progreso hacia el mínimo.
class _Progress extends StatelessWidget {
  const _Progress({required this.me});

  final Me me;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final ready = me.canRequestRecommendation;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          l10n.favoritesProgress(me.favoritesCount, me.minFavorites),
          key: const Key('favorites_progress'),
          style: Theme.of(context).textTheme.headlineSmall,
        ),
        const SizedBox(height: 8),
        LinearProgressIndicator(
          value: (me.favoritesCount / me.minFavorites).clamp(0.0, 1.0),
        ),
        const SizedBox(height: 8),
        Text(
          ready
              ? l10n.favoritesComplete
              : l10n.favoritesNeedMore(me.missingFavorites),
          key: const Key('favorites_hint'),
        ),
      ],
    );
  }
}

class _MovieTile extends StatelessWidget {
  const _MovieTile({
    required this.movie,
    required this.isFavorite,
    required this.busy,
    required this.onToggle,
  });

  final Movie movie;
  final bool isFavorite;
  final bool busy;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return ListTile(
      key: Key('movie_tile_${movie.id}'),
      contentPadding: EdgeInsets.zero,
      leading: SizedBox(
        width: 36,
        child: PosterImage(
          posterPath: movie.posterPath,
          size: PosterSize.w185,
          radius: AppRadius.sm,
        ),
      ),
      title: Text(movie.title),
      subtitle: movie.year == null ? null : Text(movie.year!),
      trailing: busy
          ? const SizedBox(
              height: 24,
              width: 24,
              child: CircularProgressIndicator(strokeWidth: 2),
            )
          : Icon(
              isFavorite ? Icons.favorite : Icons.favorite_border,
              color: isFavorite ? AppColors.primary : AppColors.textSecondary,
              semanticLabel: isFavorite
                  ? l10n.removeFavoriteTooltip
                  : l10n.addFavoriteTooltip,
            ),
      onTap: busy ? null : onToggle,
    );
  }
}
