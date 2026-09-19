import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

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
        child: me.hasError
            ? Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(l10n.splashError, key: const Key('splash_error')),
                  const SizedBox(height: 12),
                  FilledButton.tonal(
                    key: const Key('splash_retry_button'),
                    onPressed: () => ref.invalidate(meControllerProvider),
                    child: Text(l10n.retryButton),
                  ),
                ],
              )
            : const CircularProgressIndicator(),
      ),
    );
  }
}
