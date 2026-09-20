import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/brand_logo.dart';
import '../../l10n/app_localizations.dart';

/// Estructura con las dos secciones principales (Inicio y Mi perfil). En
/// escritorio, barra superior con el logo horizontal y las dos secciones; en
/// móvil, encabezado compacto con el isotipo y barra de navegación inferior.
class AppShell extends StatelessWidget {
  const AppShell({super.key, required this.navigationShell});

  final StatefulNavigationShell navigationShell;

  void _select(int index) {
    // Tocar la sección activa vuelve a su raíz.
    navigationShell.goBranch(
      index,
      initialLocation: index == navigationShell.currentIndex,
    );
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final destinations = [
      (
        icon: Icons.home_outlined,
        selectedIcon: Icons.home_rounded,
        label: l10n.tabHome,
      ),
      (
        icon: Icons.person_outline,
        selectedIcon: Icons.person_rounded,
        label: l10n.tabProfile,
      ),
    ];

    return LayoutBuilder(
      builder: (context, constraints) {
        if (constraints.maxWidth >= AppBreakpoints.wide) {
          return Scaffold(
            body: Column(
              children: [
                _DesktopHeader(
                  destinations: destinations,
                  selectedIndex: navigationShell.currentIndex,
                  onSelected: _select,
                ),
                Expanded(child: navigationShell),
              ],
            ),
          );
        }
        return Scaffold(
          body: Column(
            children: [
              const _MobileHeader(),
              Expanded(child: navigationShell),
            ],
          ),
          bottomNavigationBar: DecoratedBox(
            decoration: const BoxDecoration(
              border: Border(top: BorderSide(color: AppColors.border)),
            ),
            child: NavigationBar(
              selectedIndex: navigationShell.currentIndex,
              onDestinationSelected: _select,
              destinations: [
                for (final d in destinations)
                  NavigationDestination(
                    icon: Icon(d.icon),
                    selectedIcon: Icon(d.selectedIcon),
                    label: d.label,
                  ),
              ],
            ),
          ),
        );
      },
    );
  }
}

typedef _Destination = ({IconData icon, IconData selectedIcon, String label});

/// Barra superior de escritorio: alineada con el ancho del contenido para que
/// el logo y las secciones queden sobre la misma columna que la página.
class _DesktopHeader extends StatelessWidget {
  const _DesktopHeader({
    required this.destinations,
    required this.selectedIndex,
    required this.onSelected,
  });

  final List<_Destination> destinations;
  final int selectedIndex;
  final ValueChanged<int> onSelected;

  static const height = 80.0;

  @override
  Widget build(BuildContext context) {
    return Container(
      key: const Key('desktop_header'),
      height: height,
      decoration: const BoxDecoration(
        color: AppColors.background,
        border: Border(bottom: BorderSide(color: AppColors.border)),
      ),
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(
            maxWidth: AppBreakpoints.contentMaxWidth + 2 * AppSpacing.xxl,
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: AppSpacing.xxl),
            child: Row(
              children: [
                const BrandLogo.horizontal(
                  height: AppBrandSizes.horizontalHeader,
                ),
                const Spacer(),
                for (final (index, d) in destinations.indexed) ...[
                  if (index > 0) const SizedBox(width: AppSpacing.sm),
                  _NavItem(
                    destination: d,
                    selected: index == selectedIndex,
                    onTap: () => onSelected(index),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _NavItem extends StatelessWidget {
  const _NavItem({
    required this.destination,
    required this.selected,
    required this.onTap,
  });

  final _Destination destination;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final color = selected ? AppColors.textPrimary : AppColors.textSecondary;
    return Semantics(
      button: true,
      selected: selected,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(AppRadius.md),
        child: Padding(
          padding: const EdgeInsets.symmetric(
            horizontal: AppSpacing.lg,
            vertical: AppSpacing.md,
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(
                    selected ? destination.selectedIcon : destination.icon,
                    size: 22,
                    color: selected ? AppColors.accent : color,
                  ),
                  const SizedBox(width: AppSpacing.sm),
                  Text(
                    destination.label,
                    style: TextStyle(
                      color: color,
                      fontSize: 15,
                      fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
                    ),
                  ),
                ],
              ),
              const SizedBox(height: AppSpacing.xs),
              // Subrayado de la sección activa.
              AnimatedContainer(
                duration: const Duration(milliseconds: 150),
                height: 3,
                width: selected ? 28 : 0,
                decoration: BoxDecoration(
                  color: AppColors.accent,
                  borderRadius: BorderRadius.circular(AppRadius.pill),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Encabezado de móvil: solo el isotipo, centrado. El logo horizontal no
/// entra sin volverse ilegible.
class _MobileHeader extends StatelessWidget {
  const _MobileHeader();

  @override
  Widget build(BuildContext context) {
    return Container(
      key: const Key('mobile_header'),
      decoration: const BoxDecoration(
        color: AppColors.background,
        border: Border(bottom: BorderSide(color: AppColors.border)),
      ),
      child: const SafeArea(
        bottom: false,
        child: SizedBox(
          height: 56,
          child: Center(
            child: BrandLogo.isotipo(height: AppBrandSizes.isotipoHeader),
          ),
        ),
      ),
    );
  }
}
