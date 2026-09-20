import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/poster_image.dart';
import '../../l10n/app_localizations.dart';
import '../movies/movie_detail_dialog.dart';
import 'recommendation.dart';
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

    final details = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Expanded(
              child: Text(
                l10n.recoResultTitle.toUpperCase(),
                style: text.bodySmall?.copyWith(
                  color: AppColors.primary,
                  letterSpacing: 1.2,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
            const RecommendationStatusPill(
              status: RecommendationStatus.completed,
            ),
          ],
        ),
        const SizedBox(height: AppSpacing.sm),
        Text(
          movie.title,
          key: const Key('result_title'),
          style: text.headlineMedium,
        ),
        const SizedBox(height: AppSpacing.lg),
        Container(
          width: double.infinity,
          padding: const EdgeInsets.all(AppSpacing.lg),
          decoration: BoxDecoration(
            color: AppColors.background.withValues(alpha: 0.5),
            borderRadius: BorderRadius.circular(AppRadius.md),
            border: const Border(
              left: BorderSide(color: AppColors.primary, width: 3),
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(l10n.recoWhyTitle, style: text.titleSmall),
              const SizedBox(height: AppSpacing.xs),
              Text(
                movie.reasoning,
                key: const Key('result_reasoning'),
                style: text.bodyLarge,
              ),
            ],
          ),
        ),
        const SizedBox(height: AppSpacing.lg),
        FeedbackButtons(requestId: requestId, feedback: feedback),
        const SizedBox(height: AppSpacing.xl),
        Wrap(
          spacing: AppSpacing.md,
          runSpacing: AppSpacing.md,
          children: [
            FilledButton(
              key: const Key('view_details_button'),
              onPressed: () => showMovieDetailDialog(
                context,
                movieId: movie.tmdbMovieId,
                title: movie.title,
                posterPath: movie.posterPath,
                reasoning: movie.reasoning,
              ),
              child: Text(l10n.recoViewDetails),
            ),
            OutlinedButton(
              key: const Key('ask_another_button'),
              onPressed: ref
                  .read(recommendationControllerProvider.notifier)
                  .reset,
              child: Text(l10n.recoAskAnother),
            ),
          ],
        ),
      ],
    );

    return AppCard(
      key: const Key('recommendation_result'),
      elevated: true,
      child: LayoutBuilder(
        builder: (context, constraints) {
          final poster = SizedBox(
            width: 170,
            child: PosterImage(
              posterPath: movie.posterPath,
              size: PosterSize.w342,
            ),
          );
          if (constraints.maxWidth < 560) {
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
              const SizedBox(width: AppSpacing.xl),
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
                child: Text(l10n.recoFailedTitle, style: text.titleLarge),
              ),
              const RecommendationStatusPill(
                status: RecommendationStatus.failed,
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.sm),
          Text(l10n.recoFailedBody, style: text.bodyLarge),
          const SizedBox(height: AppSpacing.lg),
          FilledButton(
            key: const Key('try_again_button'),
            onPressed: ref
                .read(recommendationControllerProvider.notifier)
                .reset,
            child: Text(l10n.recoTryAgain),
          ),
        ],
      ),
    );
  }
}
