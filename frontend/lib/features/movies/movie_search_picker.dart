import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/poster_image.dart';
import '../../core/widgets/poster_wrap.dart';
import '../../core/widgets/round_badge.dart';
import '../../l10n/app_localizations.dart';
import '../favorites/favorites_controller.dart';
import 'movie.dart';
import 'movies_repository.dart';

/// Búsqueda de películas con resultados en una grilla de pósters; tocar un
/// póster agrega o quita la película de favoritas (se guarda al instante). Sin
/// texto muestra las populares. Lo usan el onboarding y "Agregar favoritas" en
/// Mi perfil: no hay límite máximo de favoritas, solo un mínimo para pedir
/// recomendaciones.
///
/// No hace scroll por sí mismo: se ubica dentro de una lista o un diálogo con
/// desplazamiento.
class MovieSearchPicker extends ConsumerStatefulWidget {
  const MovieSearchPicker({
    super.key,
    this.onOpen,
    this.popularLimit,
    this.minPosterWidth = 150,
  });

  /// Si se indica, tocar un póster abre esta acción (por ejemplo la ficha) en
  /// vez de alternar la favorita.
  final void Function(Movie movie)? onOpen;

  /// Tope de populares que se muestran sin texto de búsqueda (sin límite si es
  /// nulo). No afecta a los resultados de una búsqueda.
  final int? popularLimit;

  /// Ancho mínimo de cada póster; define cuántas columnas entran.
  final double minPosterWidth;

  @override
  ConsumerState<MovieSearchPicker> createState() => _MovieSearchPickerState();
}

class _MovieSearchPickerState extends ConsumerState<MovieSearchPicker> {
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
    final favorites = ref.watch(favoritesControllerProvider).value ?? const [];
    final favoriteIds = {for (final f in favorites) f.tmdbMovieId};
    final language = Localizations.localeOf(context).languageCode;
    final results = ref.watch(movieSearchProvider((_query, language)));

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        TextField(
          key: const Key('movie_search_field'),
          controller: _search,
          onChanged: _onSearchChanged,
          decoration: InputDecoration(
            labelText: l10n.searchLabel,
            prefixIcon: const Icon(Icons.search_rounded),
          ),
        ),
        const SizedBox(height: AppSpacing.xl),
        Text(
          _query.isEmpty ? l10n.searchPopularHeader : l10n.searchResultsHeader,
          style: text.titleMedium,
        ),
        const SizedBox(height: AppSpacing.md),
        results.when(
          loading: () => const Padding(
            padding: EdgeInsets.all(AppSpacing.xxl),
            child: Center(child: CircularProgressIndicator()),
          ),
          error: (_, _) => Padding(
            padding: const EdgeInsets.symmetric(vertical: AppSpacing.lg),
            child: Text(l10n.searchError, key: const Key('search_error')),
          ),
          data: (all) {
            final limit = widget.popularLimit;
            final movies = _query.isEmpty && limit != null
                ? all.take(limit).toList()
                : all;
            return movies.isEmpty
                ? Padding(
                    padding: const EdgeInsets.symmetric(
                      vertical: AppSpacing.lg,
                    ),
                    child: Text(
                      l10n.searchNoResults,
                      key: const Key('search_empty'),
                      style: text.bodyLarge?.copyWith(
                        color: AppColors.textSecondary,
                      ),
                    ),
                  )
                : PosterWrap(
                    minItemWidth: widget.minPosterWidth,
                    children: [
                      for (final movie in movies)
                        _MovieTile(
                          movie: movie,
                          isFavorite: favoriteIds.contains(movie.id),
                          busy: _busy.contains(movie.id),
                          openOnly: widget.onOpen != null,
                          onToggle: () => widget.onOpen != null
                              ? widget.onOpen!(movie)
                              : _toggle(movie, favoriteIds.contains(movie.id)),
                        ),
                    ],
                  );
          },
        ),
      ],
    );
  }
}

/// Resultado de búsqueda: póster grande, título y año. El estado se ve en el
/// borde naranja y la marca de la esquina.
class _MovieTile extends StatelessWidget {
  const _MovieTile({
    required this.movie,
    required this.isFavorite,
    required this.busy,
    required this.onToggle,
    this.openOnly = false,
  });

  final bool openOnly;
  final Movie movie;
  final bool isFavorite;
  final bool busy;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final isFavorite = !openOnly && this.isFavorite;
    final label = isFavorite
        ? l10n.removeFavoriteTooltip
        : l10n.addFavoriteTooltip;
    return Semantics(
      button: true,
      selected: isFavorite,
      label: '${movie.title}. $label',
      child: InkWell(
        key: Key('movie_tile_${movie.id}'),
        onTap: busy ? null : onToggle,
        borderRadius: BorderRadius.circular(AppRadius.md),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Stack(
              children: [
                PosterImage(
                  movieId: movie.id,
                  posterPath: movie.posterPath,
                  size: PosterSize.w342,
                  border: BorderSide(
                    color: isFavorite ? AppColors.accent : AppColors.border,
                    width: isFavorite ? 3 : 1,
                  ),
                ),
                Positioned(
                  top: AppSpacing.sm,
                  right: AppSpacing.sm,
                  child: openOnly
                      ? const SizedBox.shrink()
                      : busy
                      ? const SizedBox(
                          height: 26,
                          width: 26,
                          child: CircularProgressIndicator(strokeWidth: 2.5),
                        )
                      : RoundBadge(
                          icon: isFavorite
                              ? Icons.check_rounded
                              : Icons.favorite_border_rounded,
                          filled: isFavorite,
                        ),
                ),
              ],
            ),
            const SizedBox(height: AppSpacing.sm),
            Text(
              movie.title,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: text.titleSmall,
            ),
            if (movie.year != null) Text(movie.year!, style: text.bodySmall),
          ],
        ),
      ),
    );
  }
}
