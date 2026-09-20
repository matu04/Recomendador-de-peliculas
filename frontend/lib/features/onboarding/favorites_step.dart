import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/poster_image.dart';
import '../../core/widgets/round_badge.dart';
import '../../l10n/app_localizations.dart';
import '../favorites/favorite.dart';
import '../favorites/favorites_controller.dart';
import '../me/me.dart';
import '../me/me_controller.dart';
import '../movies/movie_search_picker.dart';
import 'onboarding_step_header.dart';

/// Máximo de populares precargadas en este paso: tres filas de cuatro. La
/// búsqueda no tiene tope.
const onboardingPopularLimit = 12;

/// Ancho mínimo de cada póster: con el paso a 960 de ancho entran cuatro por fila.
const _minPosterWidth = 200.0;

/// Ancho de los espacios de la barra: en escritorio, fijo; en móvil se reparte el
/// ancho disponible entre los cinco, sin bajar de un mínimo.
const _slotWidthWide = 76.0;
const _slotWidthMin = 56.0;

/// Paso 2: buscar películas en el catálogo y marcar favoritas. Cada cambio se
/// guarda al instante; el contador sale del estado que calcula el backend.
///
/// El progreso y la acción de continuar viven en una barra compacta fija arriba:
/// no se pierden al desplazarse por los resultados.
class FavoritesStep extends ConsumerWidget {
  const FavoritesStep({
    super.key,
    required this.onBack,
    required this.onExplore,
    required this.onFinish,
  });

  final VoidCallback onBack;
  final VoidCallback onExplore;
  final VoidCallback onFinish;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final me = ref.watch(meControllerProvider).value;
    final ready = me?.canRequestRecommendation ?? false;

    return Column(
      children: [
        _StickyProgressBar(me: me, onFinish: onFinish),
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(
              AppSpacing.lg,
              AppSpacing.lg,
              AppSpacing.lg,
              AppSpacing.xl,
            ),
            children: [
              const OnboardingStepHeader(step: 2),
              const SizedBox(height: AppSpacing.lg),
              Text(l10n.favoritesTitle, style: text.titleLarge),
              const SizedBox(height: AppSpacing.lg),
              const MovieSearchPicker(
                popularLimit: onboardingPopularLimit,
                minPosterWidth: _minPosterWidth,
              ),
              const SizedBox(height: AppSpacing.xl),
              // Wrap: con texto grande o poco ancho, "Explorar" pasa a la línea de abajo
              // en vez de desbordar.
              Wrap(
                alignment: WrapAlignment.spaceBetween,
                crossAxisAlignment: WrapCrossAlignment.center,
                runSpacing: AppSpacing.sm,
                children: [
                  OutlinedButton(
                    key: const Key('back_button'),
                    onPressed: onBack,
                    child: Text(l10n.backButton),
                  ),
                  if (!ready)
                    TextButton(
                      key: const Key('explore_button'),
                      onPressed: onExplore,
                      child: Text(l10n.exploreForNow),
                    ),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }
}

/// Barra fija con el contador, las películas elegidas y el botón de continuar.
/// En pantallas anchas todo va en una fila; en móvil, en dos (texto y botón, y
/// debajo las miniaturas), para ocupar poca altura.
class _StickyProgressBar extends ConsumerWidget {
  const _StickyProgressBar({required this.me, required this.onFinish});

  final Me? me;
  final VoidCallback onFinish;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final favorites = ref.watch(favoritesControllerProvider).value ?? const [];
    final ready = me?.canRequestRecommendation ?? false;

    final progress = me == null
        ? const SizedBox.shrink()
        : Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                // Con el mínimo cumplido no hay tope: se muestra el total.
                ready
                    ? l10n.favoritesCount(me!.favoritesCount)
                    : l10n.favoritesProgress(
                        me!.favoritesCount,
                        me!.minFavorites,
                      ),
                key: const Key('favorites_progress'),
                style: text.titleMedium?.copyWith(
                  color: ready ? AppColors.success : AppColors.textPrimary,
                ),
              ),
              Text(
                ready
                    ? l10n.favoritesComplete
                    : l10n.favoritesNeedMore(me!.missingFavorites),
                key: const Key('favorites_hint'),
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: text.bodySmall,
              ),
            ],
          );

    final button = FilledButton(
      key: const Key('finish_button'),
      // Deshabilitado hasta reunir el mínimo de favoritas.
      onPressed: ready ? onFinish : null,
      style: FilledButton.styleFrom(minimumSize: const Size(0, 44)),
      child: Text(l10n.continueButton),
    );

    Widget slots(double width) => _MiniSlots(
      favorites: favorites,
      slots: me?.minFavorites ?? 5,
      slotWidth: width,
      onRemove: (f) async {
        final messenger = ScaffoldMessenger.of(context);
        try {
          await ref
              .read(favoritesControllerProvider.notifier)
              .remove(f.tmdbMovieId);
        } on Object {
          messenger.showSnackBar(
            SnackBar(content: Text(l10n.favoriteChangeError)),
          );
        }
      },
    );

    return Material(
      color: AppColors.surface,
      elevation: 0,
      child: DecoratedBox(
        key: const Key('favorites_bar'),
        decoration: const BoxDecoration(
          border: Border(bottom: BorderSide(color: AppColors.border)),
        ),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 960),
            child: Padding(
              padding: const EdgeInsets.symmetric(
                horizontal: AppSpacing.lg,
                vertical: AppSpacing.md,
              ),
              child: LayoutBuilder(
                builder: (context, constraints) {
                  if (constraints.maxWidth >= 560) {
                    return Row(
                      children: [
                        SizedBox(width: 250, child: progress),
                        const SizedBox(width: AppSpacing.lg),
                        Expanded(child: slots(_slotWidthWide)),
                        const SizedBox(width: AppSpacing.lg),
                        button,
                      ],
                    );
                  }
                  // Móvil: los cinco espacios se reparten el ancho de la fila.
                  final count = me?.minFavorites ?? 5;
                  final width =
                      ((constraints.maxWidth - (count - 1) * AppSpacing.sm) /
                              count)
                          .clamp(_slotWidthMin, _slotWidthWide);
                  return Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Row(
                        children: [
                          Expanded(child: progress),
                          const SizedBox(width: AppSpacing.md),
                          button,
                        ],
                      ),
                      const SizedBox(height: AppSpacing.sm),
                      slots(width),
                    ],
                  );
                },
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Espacios de las elegidas más ranuras vacías hasta el mínimo, en una sola
/// fila que se desplaza si hay más de las que caben (no crece hacia abajo).
const _badgeInset = 10.0;

class _MiniSlots extends StatelessWidget {
  const _MiniSlots({
    required this.favorites,
    required this.slots,
    required this.slotWidth,
    required this.onRemove,
  });

  final List<Favorite> favorites;
  final int slots;
  final double slotWidth;
  final ValueChanged<Favorite> onRemove;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final empty = (slots - favorites.length).clamp(0, slots);
    final height = slotWidth * 3 / 2;
    return SizedBox(
      // Margen arriba para la insignia de quitar, que sobresale del póster.
      height: height + _badgeInset,
      child: ListView(
        scrollDirection: Axis.horizontal,
        children: [
          for (final f in favorites)
            Padding(
              padding: const EdgeInsets.only(
                right: AppSpacing.sm,
                top: _badgeInset,
              ),
              child: SizedBox(
                key: Key('favorite_chip_${f.tmdbMovieId}'),
                width: slotWidth,
                child: Stack(
                  clipBehavior: Clip.none,
                  children: [
                    PosterImage(
                      movieId: f.tmdbMovieId,
                      posterPath: f.posterPath,
                      size: PosterSize.w185,
                      radius: AppRadius.sm,
                      border: const BorderSide(
                        color: AppColors.accent,
                        width: 2,
                      ),
                    ),
                    Positioned(
                      top: -10,
                      right: -8,
                      child: RoundBadge(
                        icon: Icons.close_rounded,
                        tooltip: l10n.removeFavoriteTooltip,
                        size: 24,
                        onTap: () => onRemove(f),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          for (var i = 0; i < empty; i++)
            Padding(
              padding: const EdgeInsets.only(
                right: AppSpacing.sm,
                top: _badgeInset,
              ),
              child: SizedBox(
                key: Key('favorite_slot_${favorites.length + i + 1}'),
                width: slotWidth,
                height: height,
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: AppColors.background,
                    borderRadius: BorderRadius.circular(AppRadius.sm),
                    border: Border.all(color: AppColors.border),
                  ),
                  child: Center(
                    child: Text(
                      '${favorites.length + i + 1}',
                      style: Theme.of(context).textTheme.titleSmall
                          ?.copyWith(color: AppColors.border),
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}
