import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../l10n/app_localizations.dart';
import 'auth_controller.dart';
import 'auth_form.dart';

class RegisterPage extends ConsumerWidget {
  const RegisterPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    return AuthForm(
      title: l10n.registerTitle,
      submitLabel: l10n.registerButton,
      onSubmit: ref.read(authControllerProvider.notifier).register,
      switchLabel: l10n.goToLogin,
      onSwitch: () => context.go('/login'),
    );
  }
}
