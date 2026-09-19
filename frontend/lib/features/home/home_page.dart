import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../l10n/app_localizations.dart';
import '../auth/auth_controller.dart';
import '../me/me.dart';
import '../me/me_controller.dart';
import 'recommendation_gate_card.dart';

class HomePage extends ConsumerWidget {
  const HomePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final username = ref.watch(authControllerProvider)?.username ?? '';
    final me = ref.watch(meControllerProvider).value;

    return SafeArea(
      child: ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Text(
            l10n.homeGreeting(username),
            style: Theme.of(context).textTheme.headlineMedium,
          ),
          const SizedBox(height: 16),
          if (me != null) ...[
            if (!me.onboardingCompleted) _OnboardingBanner(me: me),
            RecommendationGateCard(me: me),
            const SizedBox(height: 16),
            Text(
              l10n.homeFavoritesCount(me.favoritesCount),
              key: const Key('favorites_count'),
            ),
          ],
        ],
      ),
    );
  }
}

class _OnboardingBanner extends StatelessWidget {
  const _OnboardingBanner({required this.me});

  final Me me;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Card(
      key: const Key('onboarding_banner'),
      color: Theme.of(context).colorScheme.primaryContainer,
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              l10n.homeOnboardingBannerTitle,
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            Text(l10n.homeOnboardingBannerBody(me.minFavorites)),
            const SizedBox(height: 12),
            FilledButton(
              key: const Key('resume_onboarding_button'),
              onPressed: () => context.go('/onboarding'),
              child: Text(l10n.homeContinueOnboarding),
            ),
          ],
        ),
      ),
    );
  }
}
