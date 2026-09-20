import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/movie_poster_card.dart';
import '../../core/widgets/section_header.dart';
import '../../l10n/app_localizations.dart';
import '../movies/movie_detail_dialog.dart';
import '../movies/movies_repository.dart';

/// Tres películas destacadas de TMDB (sin Groq). Título y póster abren la ficha.
class FeaturedSection extends ConsumerWidget {
  const FeaturedSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final featured = ref.watch(featuredMoviesProvider);

    return Column(
      key: const Key('featured_section'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SectionHeader(
          title: l10n.featuredTitle,
          subtitle: l10n.featuredSubtitle,
        ),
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
                onPressed: () => ref.invalidate(featuredMoviesProvider),
                child: Text(l10n.retryButton),
              ),
            ],
          ),
          data: (movies) => LayoutBuilder(
            builder: (context, constraints) {
              // En móvil los pósters van más juntos para que los tres quepan
              // con un tamaño razonable, sin desplazamiento horizontal.
              final gap = constraints.maxWidth < AppBreakpoints.wide
                  ? AppSpacing.md
                  : AppSpacing.xl;
              final width = (constraints.maxWidth - 2 * gap) / 3;
              return Row(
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
