import 'package:flutter/material.dart';

import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';

/// Indicador de avance del onboarding: una barra segmentada y el texto
/// "Paso X de Y". Los pasos ya alcanzados van en naranja.
class OnboardingStepHeader extends StatelessWidget {
  const OnboardingStepHeader({super.key, required this.step, this.total = 2});

  final int step;
  final int total;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            for (var i = 1; i <= total; i++) ...[
              if (i > 1) const SizedBox(width: AppSpacing.sm),
              Expanded(
                child: Container(
                  height: 4,
                  decoration: BoxDecoration(
                    color: i <= step ? AppColors.accent : AppColors.border,
                    borderRadius: BorderRadius.circular(AppRadius.pill),
                  ),
                ),
              ),
            ],
          ],
        ),
        const SizedBox(height: AppSpacing.md),
        Text(
          l10n.onboardingStepLabel(step, total),
          style: Theme.of(context).textTheme.labelLarge
              ?.copyWith(color: AppColors.accent),
        ),
      ],
    );
  }
}
