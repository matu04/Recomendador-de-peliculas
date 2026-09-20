import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/page_scroll.dart';
import '../../l10n/app_localizations.dart';
import '../auth/auth_controller.dart';
import '../me/me.dart';
import '../me/me_controller.dart';
import '../profile/user_avatar.dart';
import '../recommendations/recommendation_section.dart';
import 'featured_section.dart';

class HomePage extends ConsumerWidget {
  const HomePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final sessionName = ref.watch(authControllerProvider)?.username ?? '';
    final me = ref.watch(meControllerProvider).value;
    final name = me?.displayName ?? sessionName;

    return SafeArea(
      child: PageScroll(
        children: [
          Row(
            children: [
              UserAvatar(key: const Key('home_avatar'), name: name, radius: 24),
              const SizedBox(width: AppSpacing.md),
              Expanded(
                child: Text(
                  l10n.homeGreeting(name),
                  key: const Key('home_greeting'),
                  style: text.headlineMedium,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.xs),
          Text(
            l10n.homeSubtitle,
            style: text.bodyLarge?.copyWith(color: AppColors.textSecondary),
          ),
          const SizedBox(height: AppSpacing.xl),
          if (me != null) ...[
            if (!me.onboardingCompleted) ...[
              _OnboardingBanner(me: me),
              const SizedBox(height: AppSpacing.lg),
            ],
            RecommendationSection(me: me),
          ],
          const SizedBox(height: AppSpacing.xxl),
          const FeaturedSection(),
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
    final text = Theme.of(context).textTheme;
    return AppCard(
      key: const Key('onboarding_banner'),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Icon(Icons.tune, color: AppColors.primary),
              const SizedBox(width: AppSpacing.lg),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      l10n.homeOnboardingBannerTitle,
                      style: text.titleMedium,
                    ),
                    Text(
                      l10n.homeOnboardingBannerBody(me.minFavorites),
                      style: text.bodySmall,
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.md),
          FilledButton(
            key: const Key('resume_onboarding_button'),
            onPressed: () => context.go('/onboarding'),
            child: Text(l10n.homeContinueOnboarding),
          ),
        ],
      ),
    );
  }
}
