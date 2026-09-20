import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/brand_logo.dart';
import '../../l10n/app_localizations.dart';
import '../me/me_controller.dart';
import 'favorites_step.dart';
import 'genres_step.dart';

/// Onboarding en dos pasos: gustos (géneros y descripción) y películas
/// favoritas. Todo se guarda en el backend al avanzar, así que si el usuario
/// cierra la app puede retomarlo: arranca en el primer paso pendiente.
class OnboardingPage extends ConsumerStatefulWidget {
  const OnboardingPage({super.key, this.editingPreferences = false});

  /// Editar solo los gustos desde Mi perfil: arranca en el paso 1 y al guardar
  /// vuelve al perfil en vez de seguir con las favoritas.
  final bool editingPreferences;

  @override
  ConsumerState<OnboardingPage> createState() => _OnboardingPageState();
}

class _OnboardingPageState extends ConsumerState<OnboardingPage> {
  // Editando los gustos siempre se empieza en el paso 1; si no, en el primer
  // paso pendiente.
  late int _step =
      !widget.editingPreferences &&
          (ref.read(meControllerProvider).value?.hasPreferences ?? false)
      ? 1
      : 0;

  void _explore() {
    ref.read(onboardingSkippedProvider.notifier).skip();
    context.go('/home');
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Scaffold(
      appBar: AppBar(
        title: Text(
          widget.editingPreferences
              ? l10n.editPreferencesTitle
              : l10n.onboardingTitle,
        ),
        leadingWidth: 72,
        leading: widget.editingPreferences
            ? IconButton(
                key: const Key('close_edit_button'),
                icon: const Icon(Icons.close),
                onPressed: () => context.go('/profile'),
              )
            : const Padding(
                padding: EdgeInsets.only(left: AppSpacing.lg),
                child: BrandLogo.isotipo(height: AppBrandSizes.isotipoHeader),
              ),
        bottom: const PreferredSize(
          preferredSize: Size.fromHeight(1),
          child: Divider(),
        ),
      ),
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            // El paso de favoritas es más ancho: cuatro pósters por fila.
            constraints: BoxConstraints(maxWidth: _step == 0 ? 720 : 960),
            child: _step == 0
                ? GenresStep(
                    showExplore: !widget.editingPreferences,
                    onSaved: () => widget.editingPreferences
                        ? context.go('/profile')
                        : setState(() => _step = 1),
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
