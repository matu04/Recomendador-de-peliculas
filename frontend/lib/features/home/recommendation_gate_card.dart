import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../l10n/app_localizations.dart';
import '../me/me.dart';

/// Se muestra en lugar del formulario mientras el usuario tenga menos favoritas
/// que el mínimo (el backend también lo exige).
class RecommendationGateCard extends StatelessWidget {
  const RecommendationGateCard({super.key, required this.me});

  final Me me;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    return AppCard(
      key: const Key('recommendation_gate_card'),
      elevated: true,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.lock_outline_rounded, color: AppColors.accent),
              const SizedBox(width: AppSpacing.sm),
              Expanded(
                child: Text(l10n.gateLockedTitle, style: text.titleLarge),
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.sm),
          Text(
            l10n.favoritesNeedMore(me.missingFavorites),
            style: text.bodyLarge,
          ),
          const SizedBox(height: AppSpacing.lg),
          FilledButton(
            key: const Key('complete_favorites_button'),
            onPressed: () => context.go('/onboarding'),
            child: Text(l10n.homeContinueOnboarding),
          ),
        ],
      ),
    );
  }
}
