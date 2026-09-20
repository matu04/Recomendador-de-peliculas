import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/brand_logo.dart';
import '../../core/widgets/inline_message.dart';
import '../../l10n/app_localizations.dart';
import 'me_controller.dart';

/// Pantalla intermedia mientras se carga el estado del usuario tras iniciar
/// sesión. Si la carga falla, ofrece reintentar.
class SplashPage extends ConsumerWidget {
  const SplashPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final me = ref.watch(meControllerProvider);
    return Scaffold(
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 360),
          child: Padding(
            padding: const EdgeInsets.all(AppSpacing.xl),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const BrandLogo.isotipo(height: 110),
                const SizedBox(height: AppSpacing.xl),
                if (me.hasError) ...[
                  InlineMessage(
                    l10n.splashError,
                    key: const Key('splash_error'),
                  ),
                  const SizedBox(height: AppSpacing.lg),
                  FilledButton(
                    key: const Key('splash_retry_button'),
                    onPressed: () => ref.invalidate(meControllerProvider),
                    child: Text(l10n.retryButton),
                  ),
                ] else
                  const SizedBox(
                    height: 28,
                    width: 28,
                    child: CircularProgressIndicator(strokeWidth: 3),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
