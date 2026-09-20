import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/movie_poster_card.dart';
import '../../core/widgets/section_header.dart';
import '../../l10n/app_localizations.dart';
import '../movies/movie_detail_dialog.dart';
import '../movies/movies_repository.dart';

/// Ancho máximo de cada póster destacado (un póster 2:3 de 200 mide 300 de alto).
const _maxPosterWidth = 200.0;

/// Películas destacadas de TMDB (sin Groq), con el título en el idioma de la
/// interfaz. Título y póster abren la ficha.
class FeaturedSection extends ConsumerWidget {
  const FeaturedSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final language = Localizations.localeOf(context).languageCode;
    final featured = ref.watch(featuredMoviesProvider(language));

    return Column(
      key: const Key('featured_section'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SectionHeader(title: l10n.featuredTitle),
        featured.when(
          loading: () => const Padding(
            padding: EdgeInsets.all(AppSpacing.xl),
            child: Center(child: CircularProgressIndicator()),
          ),
          error: (_, _) => Row(
            children: [
              Expanded(
                child: Text(
                  l10n.featuredError,
                  key: const Key('featured_error'),
                ),
              ),
              TextButton(
                onPressed: () =>
                    ref.invalidate(featuredMoviesProvider(language)),
                child: Text(l10n.retryButton),
              ),
            ],
          ),
          data: (movies) => LayoutBuilder(
            builder: (context, constraints) {
              // En móvil los pósters van más juntos para que los cuatro quepan
              // sin desplazamiento horizontal. En pantallas anchas se acota su
              // ancho para que la fila no ocupe demasiado alto y se centra.
              final gap = constraints.maxWidth < AppBreakpoints.wide
                  ? AppSpacing.sm
                  : AppSpacing.xl;
              final width = math.min(
                _maxPosterWidth,
                (constraints.maxWidth - (featuredMovieCount - 1) * gap) /
                    featuredMovieCount,
              );
              return Row(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  for (final (index, movie) in movies.indexed) ...[
                    if (index > 0) SizedBox(width: gap),
                    SizedBox(
                      width: width,
                      child: MoviePosterCard(
                        key: Key('featured_movie_${movie.id}'),
                        title: movie.title,
                        subtitle: movie.year,
                        movieId: movie.id,
                        posterPath: movie.posterPath,
                        onTap: () => showMovieDetailDialog(
                          context,
                          movieId: movie.id,
                          title: movie.title,
                          posterPath: movie.posterPath,
                        ),
                      ),
                    ),
                  ],
                ],
              );
            },
          ),
        ),
      ],
    );
  }
}
