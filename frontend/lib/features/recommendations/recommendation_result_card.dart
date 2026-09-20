import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/poster_image.dart';
import '../../l10n/app_localizations.dart';
import '../movies/localized_title.dart';
import '../movies/movie_detail_dialog.dart';
import 'recommendation.dart';
import 'recommendation_reasoning.dart';
import 'feedback_buttons.dart';
import 'recommendation_controller.dart';
import 'status_pill.dart';

/// Recomendación completada: póster, título y la explicación personalizada.
class RecommendationResultCard extends ConsumerWidget {
  const RecommendationResultCard({
    super.key,
    required this.requestId,
    required this.movie,
    this.feedback,
  });

  final String requestId;
  final RecommendedMovie movie;
  final bool? feedback;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final source = ReasoningSource(requestId: requestId, movie: movie);
    final title = localizedTitle(
      context,
      ref,
      movieId: movie.tmdbMovieId,
      savedTitle: movie.title,
    );

    final details = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(l10n.recoResultTitle.toUpperCase(), style: text.labelSmall),
        const SizedBox(height: AppSpacing.md),
        Text(
          title,
          key: const Key('result_title'),
          style: text.headlineMedium?.copyWith(fontSize: 34),
        ),
        const SizedBox(height: AppSpacing.xl),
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
              const SizedBox(height: AppSpacing.sm),
              RecommendationReasoning(
                source: source,
                textKey: const Key('result_reasoning'),
                style: text.bodyLarge?.copyWith(height: 1.6),
              ),
            ],
          ),
        ),
        const SizedBox(height: AppSpacing.xl),
        FeedbackButtons(requestId: requestId, feedback: feedback),
        const SizedBox(height: AppSpacing.xl),
        const Divider(),
        const SizedBox(height: AppSpacing.xl),
        Wrap(
          spacing: AppSpacing.md,
          runSpacing: AppSpacing.md,
          children: [
            FilledButton.icon(
              key: const Key('view_details_button'),
              icon: const Icon(Icons.movie_outlined, size: 20),
              onPressed: () => showMovieDetailDialog(
                context,
                movieId: movie.tmdbMovieId,
                title: title,
                posterPath: movie.posterPath,
                reasoning: source,
              ),
              label: Text(l10n.recoViewDetails),
            ),
            OutlinedButton.icon(
              key: const Key('ask_another_button'),
              icon: const Icon(Icons.refresh_rounded, size: 20),
              onPressed: ref
                  .read(recommendationControllerProvider.notifier)
                  .reset,
              label: Text(l10n.recoAskAnother),
            ),
          ],
        ),
      ],
    );

    return AppCard(
      key: const Key('recommendation_result'),
      elevated: true,
      highlight: true,
      padding: const EdgeInsets.all(AppSpacing.xl),
      child: LayoutBuilder(
        builder: (context, constraints) {
          // El póster es el protagonista: grande, con sombra y borde tenue.
          final wide = constraints.maxWidth >= 640;
          final poster = SizedBox(
            width: wide ? 250 : 200,
            child: PosterImage(
              movieId: movie.tmdbMovieId,
              posterPath: movie.posterPath,
              size: PosterSize.w500,
              elevated: true,
              border: const BorderSide(color: AppColors.border),
            ),
          );
          if (!wide) {
            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Center(child: poster),
                const SizedBox(height: AppSpacing.xl),
                details,
              ],
            );
          }
          return Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              poster,
              const SizedBox(width: AppSpacing.xxl),
              Expanded(child: details),
            ],
          );
        },
      ),
    );
  }
}

/// Solicitud fallida: mensaje genérico y la opción de volver a intentarlo.
class RecommendationFailedCard extends ConsumerWidget {
  const RecommendationFailedCard({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    return AppCard(
      key: const Key('recommendation_failed'),
      elevated: true,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.error_outline, color: AppColors.error),
              const SizedBox(width: AppSpacing.sm),
              Expanded(
                child: Text(l10n.recoFailedTitle, style: text.headlineSmall),
              ),
              const RecommendationStatusPill(
                status: RecommendationStatus.failed,
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.sm),
          Text(l10n.recoFailedBody, style: text.bodyLarge),
          const SizedBox(height: AppSpacing.lg),
          FilledButton.icon(
            key: const Key('try_again_button'),
            icon: const Icon(Icons.refresh_rounded, size: 20),
            onPressed: ref
                .read(recommendationControllerProvider.notifier)
                .reset,
            label: Text(l10n.recoTryAgain),
          ),
        ],
      ),
    );
  }
}
