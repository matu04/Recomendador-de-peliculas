import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/inline_message.dart';
import '../../core/widgets/poster_image.dart';
import '../../l10n/app_localizations.dart';
import '../movies/localized_title.dart';
import '../movies/movie_detail_dialog.dart';
import 'recommendation.dart';
import 'recommendation_reasoning.dart';
import 'feedback_buttons.dart';
import 'recommendation_controller.dart';
import 'section_reveal.dart';
import 'status_pill.dart';

/// Recomendación completada: póster, título y la explicación personalizada.
class RecommendationResultCard extends ConsumerStatefulWidget {
  const RecommendationResultCard({
    super.key,
    required this.requestId,
    required this.movie,
    this.feedback,
    this.params,
  });

  final String requestId;
  final RecommendedMovie movie;
  final bool? feedback;

  /// Criterios de la solicitud que produjo esta película (los del servidor, no los
  /// del formulario). Sin ellos no se puede repetir la solicitud.
  final RecommendationParams? params;

  @override
  ConsumerState<RecommendationResultCard> createState() =>
      _RecommendationResultCardState();
}

class _RecommendationResultCardState
    extends ConsumerState<RecommendationResultCard> {
  // Entre el toque y el inicio de la acción se desplaza la pantalla hacia el
  // bloque; mientras tanto no se admiten más toques.
  bool _busy = false;

  /// Lleva el bloque a la vista y recién entonces cambia su contenido.
  Future<void> _afterReveal(Future<void> Function() action) async {
    if (_busy) return;
    setState(() => _busy = true);
    await revealSection(context);
    if (!mounted) return;
    setState(() => _busy = false);
    await action();
  }

  @override
  Widget build(BuildContext context) {
    final requestId = widget.requestId;
    final movie = widget.movie;
    final feedback = widget.feedback;
    final params = widget.params;
    final flow = ref.watch(recommendationControllerProvider);
    final controller = ref.read(recommendationControllerProvider.notifier);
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
        // Primera fila: opinión y ficha.
        Wrap(
          spacing: AppSpacing.md,
          runSpacing: AppSpacing.sm,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            FeedbackButtons(requestId: requestId, feedback: feedback),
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
          ],
        ),
        const SizedBox(height: AppSpacing.xl),
        const Divider(),
        const SizedBox(height: AppSpacing.xl),
        // Segunda fila: pedir otra película (mismos criterios, o criterios nuevos).
        if (flow.error != null) ...[
          InlineMessage(
            _errorMessage(l10n, flow.error!),
            key: const Key('reco_error'),
          ),
          const SizedBox(height: AppSpacing.md),
        ],
        IntrinsicHeight(
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Expanded(
                child: _SecondaryAction(
                  buttonKey: const Key('repeat_criteria_button'),
                  icon: Icons.refresh_rounded,
                  label: l10n.recoRepeatCriteria,
                  loading: flow.submitting || _busy,
                  onPressed: params == null
                      ? null
                      : () => _afterReveal(() => controller.repeat(params)),
                ),
              ),
              const SizedBox(width: AppSpacing.md),
              Expanded(
                child: _SecondaryAction(
                  buttonKey: const Key('new_recommendation_button'),
                  icon: Icons.tune_rounded,
                  label: l10n.recoNewRecommendation,
                  onPressed: flow.submitting || _busy
                      ? null
                      : () => _afterReveal(() async => controller.reset()),
                ),
              ),
            ],
          ),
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

String _errorMessage(AppLocalizations l10n, RecommendationError error) =>
    switch (error) {
      RecommendationError.network => l10n.errorNetwork,
      RecommendationError.invalidInput => l10n.recoErrorInvalid,
      RecommendationError.notEnoughFavorites => l10n.recoErrorNotEnough,
      RecommendationError.generic => l10n.errorUnknown,
    };

/// Botón de la segunda fila: el texto puede pasar a dos líneas en pantallas
/// angostas, nunca se corta, y el alto mínimo es cómodo para el dedo.
class _SecondaryAction extends StatelessWidget {
  const _SecondaryAction({
    required this.buttonKey,
    required this.icon,
    required this.label,
    required this.onPressed,
    this.loading = false,
  });

  final Key buttonKey;
  final IconData icon;
  final String label;
  final VoidCallback? onPressed;
  final bool loading;

  @override
  Widget build(BuildContext context) {
    return OutlinedButton(
      key: buttonKey,
      style: OutlinedButton.styleFrom(
        minimumSize: const Size(0, 52),
        padding: const EdgeInsets.symmetric(
          horizontal: AppSpacing.md,
          vertical: AppSpacing.sm,
        ),
      ),
      onPressed: loading ? null : onPressed,
      child: Row(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          if (loading)
            const SizedBox(
              width: 18,
              height: 18,
              child: CircularProgressIndicator(strokeWidth: 2),
            )
          else
            Icon(icon, size: 20),
          const SizedBox(width: AppSpacing.sm),
          Flexible(
            child: Text(label, textAlign: TextAlign.center, maxLines: 2),
          ),
        ],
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
            onPressed: () async {
              final controller = ref.read(
                recommendationControllerProvider.notifier,
              );
              await revealSection(context);
              controller.reset();
            },
            label: Text(l10n.recoTryAgain),
          ),
        ],
      ),
    );
  }
}
