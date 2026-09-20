import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/inline_message.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation.dart';
import 'recommendation_controller.dart';

/// Progreso de una solicitud en curso (PENDING, PROCESSING o RETRYING): un
/// indicador giratorio con un mensaje breve, sin etiquetas técnicas de estado.
class RecommendationProgressCard extends ConsumerWidget {
  const RecommendationProgressCard({super.key, required this.flow});

  /// Pasado el cual se avisa de que está tardando más de lo habitual.
  static const slowAfter = Duration(minutes: 2);

  final RecommendationFlow flow;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final request = flow.request!;
    final body = switch (request.status) {
      RecommendationStatus.retrying => l10n.recoRetryingBody,
      RecommendationStatus.processing => l10n.recoProcessingBody,
      _ => l10n.recoPendingBody,
    };
    final slow = DateTime.now().difference(request.createdAt) > slowAfter;

    return AppCard(
      key: const Key('recommendation_progress'),
      elevated: true,
      highlight: true,
      padding: const EdgeInsets.all(AppSpacing.xl),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          // Un indicador giratorio y un mensaje breve: no hay porcentaje de
          // avance real, así que no se sugiere uno.
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (!flow.connectionLost)
                const Padding(
                  padding: EdgeInsets.only(top: 2),
                  child: SizedBox(
                    key: Key('progress_spinner'),
                    width: 26,
                    height: 26,
                    child: CircularProgressIndicator(strokeWidth: 3),
                  ),
                ),
              if (!flow.connectionLost) const SizedBox(width: AppSpacing.lg),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(l10n.recoProgressTitle, style: text.headlineSmall),
                    const SizedBox(height: AppSpacing.xs),
                    Text(
                      body,
                      key: const Key('progress_body'),
                      style: text.bodyLarge?.copyWith(
                        color: AppColors.textSecondary,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          if (flow.connectionLost) ...[
            const SizedBox(height: AppSpacing.lg),
            InlineMessage(l10n.recoConnectionLost, tone: MessageTone.warning),
            const SizedBox(height: AppSpacing.md),
            OutlinedButton(
              key: const Key('resume_tracking_button'),
              onPressed: ref
                  .read(recommendationControllerProvider.notifier)
                  .resumeTracking,
              child: Text(l10n.recoResumeButton),
            ),
          ] else if (slow) ...[
            const SizedBox(height: AppSpacing.md),
            Text(
              l10n.recoSlowBody,
              key: const Key('progress_slow'),
              style: text.bodySmall,
            ),
          ],
        ],
      ),
    );
  }
}
