import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/page_scroll.dart';
import '../../l10n/app_localizations.dart';
import '../auth/auth_controller.dart';
import '../me/me.dart';
import '../movies/movie_detail_dialog.dart';
import '../movies/movie_search_picker.dart';
import '../me/me_controller.dart';
import '../profile/user_avatar.dart';
import '../recommendations/recommendation_section.dart';
import 'featured_section.dart';

/// Máximo de populares precargadas que muestra Inicio (una sola tanda, sin
/// paginación ni carga automática).
const homePopularLimit = 18;

class HomePage extends ConsumerWidget {
  const HomePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final sessionName = ref.watch(authControllerProvider)?.username ?? '';
    final me = ref.watch(meControllerProvider).value;
    final name = me?.displayName ?? sessionName;

    return SafeArea(
      child: PageScroll(
        children: [
          _WelcomeHero(name: name),
          const SizedBox(height: AppSpacing.xl),
          if (me != null) ...[
            if (!me.onboardingCompleted) ...[
              _OnboardingBanner(me: me),
              const SizedBox(height: AppSpacing.lg),
            ],
            RecommendationSection(me: me),
          ],
          const SizedBox(height: AppSpacing.xxl),
          MovieSearchPicker(
            popularLimit: homePopularLimit,
            onOpen: (m) => showMovieDetailDialog(
              context,
              movieId: m.id,
              title: m.title,
              posterPath: m.posterPath,
            ),
          ),
          const SizedBox(height: AppSpacing.xxxl),
          const FeaturedSection(),
          const SizedBox(height: AppSpacing.xl),
        ],
      ),
    );
  }
}

/// Bienvenida de Inicio: saludo con presencia y una invitación a descubrir.
/// Un resplandor cálido muy tenue da atmósfera de sala sin recargar.
class _WelcomeHero extends StatelessWidget {
  const _WelcomeHero({required this.name});

  final String name;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final wide = MediaQuery.sizeOf(context).width >= AppBreakpoints.wide;

    return Container(
      key: const Key('home_hero'),
      padding: EdgeInsets.symmetric(
        horizontal: wide ? AppSpacing.xxl : AppSpacing.xl,
        vertical: wide ? AppSpacing.xxl : AppSpacing.xl,
      ),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(AppRadius.xl),
        border: Border.all(color: AppColors.border),
        // Calidez tenue en el borde izquierdo que se funde con la superficie.
        gradient: LinearGradient(
          begin: Alignment.centerLeft,
          end: Alignment.centerRight,
          colors: [AppColors.accent.withValues(alpha: 0.09), AppColors.surface],
        ),
      ),
      child: Row(
        children: [
          UserAvatar(
            key: const Key('home_avatar'),
            name: name,
            radius: wide ? 34 : 26,
          ),
          SizedBox(width: wide ? AppSpacing.xl : AppSpacing.lg),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  l10n.homeGreeting(name),
                  key: const Key('home_greeting'),
                  style: wide ? text.displaySmall : text.headlineMedium,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
                const SizedBox(height: AppSpacing.xs),
                Text(
                  l10n.homeSubtitle,
                  style: text.bodyLarge?.copyWith(
                    color: AppColors.textSecondary,
                    fontSize: wide ? 18 : 16,
                  ),
                ),
              ],
            ),
          ),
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
              const Icon(Icons.tune_rounded, color: AppColors.accent),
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
