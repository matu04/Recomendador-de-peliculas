import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/page_scroll.dart';
import '../../l10n/app_localizations.dart';
import '../auth/auth_controller.dart';
import '../me/me_controller.dart';
import 'edit_profile_dialog.dart';
import 'profile_sections.dart';
import 'user_avatar.dart';
import 'settings_sheet.dart';

class ProfilePage extends ConsumerWidget {
  const ProfilePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final sessionName = ref.watch(authControllerProvider)?.username ?? '';
    final me = ref.watch(meControllerProvider).value;
    // Mientras /me carga se muestra el usuario de la sesión.
    final name = me?.displayName ?? sessionName;

    return SafeArea(
      child: PageScroll(
        children: [
          _ProfileHeader(name: name, favoritesCount: me?.favoritesCount),
          const SizedBox(height: AppSpacing.xl),
          LayoutBuilder(
            builder: (context, constraints) {
              const left = [
                PreferencesSection(),
                SizedBox(height: AppSpacing.lg),
                FavoritesSection(),
              ];
              const right = [
                HistorySection(),
                SizedBox(height: AppSpacing.lg),
                WatchedSection(),
              ];
              if (constraints.maxWidth < 900) {
                return const Column(
                  children: [
                    ...left,
                    SizedBox(height: AppSpacing.lg),
                    ...right,
                  ],
                );
              }
              return const Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(child: Column(children: left)),
                  SizedBox(width: AppSpacing.lg),
                  Expanded(child: Column(children: right)),
                ],
              );
            },
          ),
        ],
      ),
    );
  }
}

class _ProfileHeader extends StatelessWidget {
  const _ProfileHeader({required this.name, required this.favoritesCount});

  final String name;
  final int? favoritesCount;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;

    return AppCard(
      key: const Key('profile_header'),
      elevated: true,
      child: Row(
        children: [
          Tooltip(
            message: l10n.profileEditTooltip,
            child: InkWell(
              key: const Key('profile_avatar'),
              customBorder: const CircleBorder(),
              onTap: () => showEditProfileDialog(context),
              child: UserAvatar(name: name, radius: 34),
            ),
          ),
          const SizedBox(width: AppSpacing.lg),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  name,
                  key: const Key('profile_username'),
                  style: text.headlineSmall,
                  overflow: TextOverflow.ellipsis,
                ),
                if (favoritesCount != null)
                  Text(
                    l10n.profileStats(favoritesCount!),
                    style: text.bodyMedium?.copyWith(
                      color: AppColors.textSecondary,
                    ),
                  ),
              ],
            ),
          ),
          IconButton(
            key: const Key('profile_edit_button'),
            tooltip: l10n.profileEditTooltip,
            icon: const Icon(Icons.edit_outlined),
            onPressed: () => showEditProfileDialog(context),
          ),
          IconButton(
            key: const Key('profile_settings_button'),
            tooltip: l10n.profileSettingsTooltip,
            icon: const Icon(Icons.settings_outlined),
            onPressed: () => showSettingsSheet(context),
          ),
        ],
      ),
    );
  }
}
