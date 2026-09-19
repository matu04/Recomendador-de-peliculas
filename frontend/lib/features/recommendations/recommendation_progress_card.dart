import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation.dart';
import 'recommendation_controller.dart';
import 'status_pill.dart';

/// Progreso de una solicitud en curso (PENDING, PROCESSING o RETRYING).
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
      RecommendationStatus.retrying => l10n.recoRetryingBody(request.attempts),
      RecommendationStatus.processing => l10n.recoProcessingBody,
      _ => l10n.recoPendingBody,
    };
    final slow = DateTime.now().difference(request.createdAt) > slowAfter;

    return AppCard(
      key: const Key('recommendation_progress'),
      elevated: true,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(l10n.recoProgressTitle, style: text.headlineSmall),
              ),
              RecommendationStatusPill(status: request.status),
            ],
          ),
          const SizedBox(height: AppSpacing.md),
          Text(body, key: const Key('progress_body'), style: text.bodyLarge),
          const SizedBox(height: AppSpacing.lg),
          if (flow.connectionLost) ...[
            Text(
              l10n.recoConnectionLost,
              style: const TextStyle(color: AppColors.warning),
            ),
            const SizedBox(height: AppSpacing.md),
            OutlinedButton(
              key: const Key('resume_tracking_button'),
              onPressed: ref
                  .read(recommendationControllerProvider.notifier)
                  .resumeTracking,
              child: Text(l10n.recoResumeButton),
            ),
          ] else ...[
            const LinearProgressIndicator(minHeight: 4),
            if (slow) ...[
              const SizedBox(height: AppSpacing.md),
              Text(
                l10n.recoSlowBody,
                key: const Key('progress_slow'),
                style: text.bodySmall,
              ),
            ],
          ],
        ],
      ),
    );
  }
}
