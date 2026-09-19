import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../l10n/app_localizations.dart';
import 'auth_controller.dart';
import 'auth_form.dart';

class LoginPage extends ConsumerWidget {
  const LoginPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    return AuthForm(
      title: l10n.loginTitle,
      submitLabel: l10n.loginButton,
      onSubmit: ref.read(authControllerProvider.notifier).login,
      switchLabel: l10n.goToRegister,
      onSwitch: () => context.go('/register'),
    );
  }
}
