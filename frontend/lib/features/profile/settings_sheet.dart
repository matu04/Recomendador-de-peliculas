import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/locale/locale_controller.dart';
import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';
import '../auth/auth_controller.dart';

/// Menú de ajustes accesible desde Mi perfil: cuenta, idioma y cierre de sesión.
Future<void> showSettingsSheet(BuildContext context) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    constraints: const BoxConstraints(maxWidth: 560),
    builder: (_) => const _SettingsSheet(),
  );
}

class _SettingsSheet extends ConsumerWidget {
  const _SettingsSheet();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final username = ref.watch(authControllerProvider)?.username ?? '';
    final language = Localizations.localeOf(context).languageCode;

    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(
          AppSpacing.xl,
          0,
          AppSpacing.xl,
          AppSpacing.xl,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(l10n.settingsTitle, style: text.titleLarge),
            const SizedBox(height: AppSpacing.lg),
            Text(l10n.settingsAccount, style: text.titleSmall),
            const SizedBox(height: AppSpacing.xs),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: const Icon(Icons.person_outline),
              title: Text(l10n.settingsUser),
              subtitle: Text(username, key: const Key('settings_username')),
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              enabled: false,
              leading: const Icon(Icons.lock_outline),
              title: Text(l10n.settingsChangePassword),
              subtitle: Text(l10n.settingsComingSoon),
            ),
            const Divider(),
            const SizedBox(height: AppSpacing.md),
            Text(l10n.profileLanguage, style: text.titleSmall),
            const SizedBox(height: AppSpacing.sm),
            SegmentedButton<String>(
              key: const Key('language_selector'),
              showSelectedIcon: false,
              segments: [
                ButtonSegment(value: 'es', label: Text(l10n.languageSpanish)),
                ButtonSegment(value: 'en', label: Text(l10n.languageEnglish)),
              ],
              selected: {language},
              onSelectionChanged: (selection) => ref
                  .read(localeControllerProvider.notifier)
                  .setLocale(Locale(selection.first)),
            ),
            const SizedBox(height: AppSpacing.xl),
            OutlinedButton.icon(
              key: const Key('logout_button'),
              onPressed: () {
                Navigator.of(context).pop();
                ref.read(authControllerProvider.notifier).logout();
              },
              icon: const Icon(Icons.logout),
              label: Text(l10n.logoutButton),
            ),
          ],
        ),
      ),
    );
  }
}
