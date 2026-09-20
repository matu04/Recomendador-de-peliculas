import 'package:flutter/material.dart';

import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation.dart';

/// Etiqueta de color con el estado de una solicitud. El color refuerza el texto,
/// nunca lo reemplaza.
class RecommendationStatusPill extends StatelessWidget {
  const RecommendationStatusPill({super.key, required this.status});

  final RecommendationStatus status;

  @override
  Widget build(BuildContext context) {
    // Una recomendación lista se muestra con su contenido, no con una etiqueta.
    if (status == RecommendationStatus.completed) {
      return const SizedBox.shrink();
    }
    final l10n = AppLocalizations.of(context);
    final (label, color) = switch (status) {
      RecommendationStatus.pending => (
        l10n.statusPending,
        AppColors.textSecondary,
      ),
      RecommendationStatus.processing => (
        l10n.statusProcessing,
        AppColors.primary,
      ),
      RecommendationStatus.retrying => (l10n.statusRetrying, AppColors.warning),
      RecommendationStatus.completed => ('', AppColors.success),
      RecommendationStatus.failed => (l10n.statusFailed, AppColors.error),
    };
    return Container(
      key: Key('status_pill_${status.name}'),
      padding: const EdgeInsets.symmetric(
        horizontal: AppSpacing.md,
        vertical: AppSpacing.xs + 1,
      ),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.16),
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: color.withValues(alpha: 0.6)),
      ),
      child: Text(
        label,
        style: TextStyle(
          color: color,
          fontSize: 12,
          fontWeight: FontWeight.w700,
        ),
      ),
    );
  }
}
