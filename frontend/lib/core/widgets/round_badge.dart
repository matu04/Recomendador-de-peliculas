import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Insignia circular sobre un póster (marca de selección, quitar). Si tiene
/// [onTap] es un botón con [tooltip]; el área táctil es mayor que el dibujo.
class RoundBadge extends StatelessWidget {
  const RoundBadge({
    super.key,
    required this.icon,
    this.tooltip,
    this.onTap,
    this.filled = false,
    this.size = 26,
  });

  final IconData icon;
  final String? tooltip;
  final VoidCallback? onTap;
  final bool filled;
  final double size;

  @override
  Widget build(BuildContext context) {
    final badge = Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: filled
            ? AppColors.accent
            : AppColors.background.withValues(alpha: 0.85),
      ),
      child: Icon(
        icon,
        size: size * 0.62,
        color: filled ? AppColors.onAccent : AppColors.textPrimary,
      ),
    );
    if (onTap == null) return badge;
    return Tooltip(
      message: tooltip ?? '',
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: onTap,
        child: Padding(padding: const EdgeInsets.all(4), child: badge),
      ),
    );
  }
}
