import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../../l10n/app_localizations.dart';
import '../me/me.dart';

/// Punto de entrada de las recomendaciones. Mientras el usuario tenga menos
/// favoritas que el mínimo, la solicitud está bloqueada (el backend también lo
/// exige). La solicitud en sí llega en el próximo bloque.
class RecommendationGateCard extends StatelessWidget {
  const RecommendationGateCard({super.key, required this.me});

  final Me me;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final unlocked = me.canRequestRecommendation;
    return Card(
      key: const Key('recommendation_gate_card'),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(unlocked ? Icons.auto_awesome : Icons.lock_outline),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    unlocked ? l10n.gateUnlockedTitle : l10n.gateLockedTitle,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Text(
              unlocked
                  ? l10n.gateUnlockedBody
                  : l10n.favoritesNeedMore(me.missingFavorites),
            ),
            const SizedBox(height: 12),
            if (unlocked) ...[
              // Deshabilitado a propósito: la solicitud llega en el próximo bloque.
              FilledButton(
                key: const Key('request_recommendation_button'),
                onPressed: null,
                child: Text(l10n.gateRequestButton),
              ),
              const SizedBox(height: 8),
              Text(
                l10n.gateComingSoon,
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ] else
              FilledButton(
                key: const Key('complete_favorites_button'),
                onPressed: () => context.go('/onboarding'),
                child: Text(l10n.homeContinueOnboarding),
              ),
          ],
        ),
      ),
    );
  }
}
