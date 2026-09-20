import 'package:flutter/material.dart';

import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';

/// Puntuación de 1 a 5 estrellas. Tocar una estrella la elige (también cuando
/// aún no hay puntuación); cada una tiene la clave `<keyPrefix>_<n>`.
class StarRating extends StatelessWidget {
  const StarRating({
    super.key,
    required this.rating,
    required this.onChanged,
    this.keyPrefix = 'star',
    this.size = 28,
  });

  final int? rating;
  final ValueChanged<int> onChanged;
  final String keyPrefix;
  final double size;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    // FittedBox: en un espacio muy angosto las estrellas se reducen en vez de
    // desbordar.
    return FittedBox(
      fit: BoxFit.scaleDown,
      alignment: Alignment.centerLeft,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (var star = 1; star <= 5; star++)
            IconButton(
              key: Key('${keyPrefix}_$star'),
              tooltip: l10n.ratingStarTooltip(star),
              style: IconButton.styleFrom(
                hoverColor: AppColors.accent.withValues(alpha: 0.15),
                highlightColor: AppColors.accent.withValues(alpha: 0.25),
                padding: EdgeInsets.zero,
                minimumSize: Size.square(size + 8),
                maximumSize: Size.square(size + 8),
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              iconSize: size,
              icon: Icon(
                star <= (rating ?? 0)
                    ? Icons.star_rounded
                    : Icons.star_border_rounded,
                color: star <= (rating ?? 0)
                    ? AppColors.accent
                    : AppColors.textSecondary,
              ),
              onPressed: () => onChanged(star),
            ),
        ],
      ),
    );
  }
}
