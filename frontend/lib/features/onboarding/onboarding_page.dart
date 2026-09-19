import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../l10n/app_localizations.dart';
import '../me/me_controller.dart';
import 'favorites_step.dart';
import 'genres_step.dart';

/// Onboarding en dos pasos: gustos (géneros y descripción) y películas
/// favoritas. Todo se guarda en el backend al avanzar, así que si el usuario
/// cierra la app puede retomarlo: arranca en el primer paso pendiente.
class OnboardingPage extends ConsumerStatefulWidget {
  const OnboardingPage({super.key});

  @override
  ConsumerState<OnboardingPage> createState() => _OnboardingPageState();
}

class _OnboardingPageState extends ConsumerState<OnboardingPage> {
  late int _step =
      (ref.read(meControllerProvider).value?.hasPreferences ?? false) ? 1 : 0;

  void _explore() {
    ref.read(onboardingSkippedProvider.notifier).skip();
    context.go('/home');
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Scaffold(
      appBar: AppBar(title: Text(l10n.onboardingTitle)),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 720),
            child: _step == 0
                ? GenresStep(
                    onSaved: () => setState(() => _step = 1),
                    onExplore: _explore,
                  )
                : FavoritesStep(
                    onBack: () => setState(() => _step = 0),
                    onExplore: _explore,
                    onFinish: () => context.go('/home'),
                  ),
          ),
        ),
      ),
    );
  }
}
