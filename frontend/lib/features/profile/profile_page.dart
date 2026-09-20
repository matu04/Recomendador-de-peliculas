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
          const PreferencesSection(),
          const SizedBox(height: AppSpacing.xl),
          const FavoritesSection(),
          const SizedBox(height: AppSpacing.xl),
          // Vistas y "Me interesa": lado a lado en pantallas anchas; cada una con su
          // propia paginación. El historial de recomendaciones va debajo.
          LayoutBuilder(
            builder: (context, constraints) {
              if (constraints.maxWidth < 900) {
                return const Column(
                  children: [
                    WatchedSection(),
                    SizedBox(height: AppSpacing.xl),
                    InterestsSection(),
                  ],
                );
              }
              // Mismo alto visual: ambas tarjetas se estiran a la más alta.
              return const IntrinsicHeight(
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Expanded(child: WatchedSection()),
                    SizedBox(width: AppSpacing.xl),
                    Expanded(child: InterestsSection()),
                  ],
                ),
              );
            },
          ),
          const SizedBox(height: AppSpacing.xl),
          const HistorySection(),
        ],
      ),
    );
  }
}

/// Cabecera personal: foto circular, nombre visible y acciones. En pantallas
/// angostas las acciones pasan debajo para que el nombre tenga espacio.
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
      padding: const EdgeInsets.all(AppSpacing.xl),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final narrow = constraints.maxWidth < 520;

          final avatar = Tooltip(
            message: l10n.profileEditTooltip,
            child: InkWell(
              key: const Key('profile_avatar'),
              customBorder: const CircleBorder(),
              onTap: () => showEditProfileDialog(context),
              child: Container(
                padding: const EdgeInsets.all(3),
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  border: Border.all(color: AppColors.accent, width: 2),
                ),
                child: UserAvatar(name: name, radius: narrow ? 36 : 46),
              ),
            ),
          );

          final identity = Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                name,
                key: const Key('profile_username'),
                style: text.headlineMedium,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
              if (favoritesCount != null) ...[
                const SizedBox(height: AppSpacing.xs),
                Text(
                  l10n.profileStats(favoritesCount!),
                  style: text.bodyLarge?.copyWith(
                    color: AppColors.textSecondary,
                  ),
                ),
              ],
            ],
          );

          final edit = OutlinedButton.icon(
            key: const Key('profile_edit_button'),
            icon: const Icon(Icons.edit_outlined, size: 18),
            label: Text(l10n.profileEdit),
            onPressed: () => showEditProfileDialog(context),
          );
          final settings = IconButton.outlined(
            key: const Key('profile_settings_button'),
            tooltip: l10n.profileSettingsTooltip,
            icon: const Icon(Icons.settings_outlined),
            onPressed: () => showSettingsSheet(context),
          );

          if (narrow) {
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    avatar,
                    const SizedBox(width: AppSpacing.lg),
                    Expanded(child: identity),
                  ],
                ),
                const SizedBox(height: AppSpacing.lg),
                Row(
                  children: [
                    Expanded(child: edit),
                    const SizedBox(width: AppSpacing.sm),
                    settings,
                  ],
                ),
              ],
            );
          }
          return Row(
            children: [
              avatar,
              const SizedBox(width: AppSpacing.xl),
              Expanded(child: identity),
              const SizedBox(width: AppSpacing.lg),
              edit,
              const SizedBox(width: AppSpacing.sm),
              settings,
            ],
          );
        },
      ),
    );
  }
}
