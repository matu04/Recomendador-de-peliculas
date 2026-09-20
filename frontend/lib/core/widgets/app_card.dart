import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Tarjeta base: superficie azul oscuro, borde sutil, radio consistente y una
/// sombra discreta. [elevated] usa la superficie más clara para destacar y
/// [highlight] añade un borde naranja tenue para el momento central de una
/// pantalla (por ejemplo, la recomendación).
class AppCard extends StatelessWidget {
  const AppCard({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(AppSpacing.xl),
    this.elevated = false,
    this.highlight = false,
    this.gradient,
    this.onTap,
  });

  final Widget child;
  final EdgeInsetsGeometry padding;
  final bool elevated;
  final bool highlight;
  final Gradient? gradient;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final radius = BorderRadius.circular(AppRadius.lg);
    return DecoratedBox(
      decoration: BoxDecoration(
        color: gradient == null
            ? (elevated ? AppColors.surfaceElevated : AppColors.surface)
            : null,
        gradient: gradient,
        borderRadius: radius,
        border: Border.all(
          color: highlight
              ? AppColors.accent.withValues(alpha: 0.55)
              : AppColors.border,
        ),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.2),
            blurRadius: 14,
            offset: const Offset(0, 5),
          ),
        ],
      ),
      child: Material(
        type: MaterialType.transparency,
        borderRadius: radius,
        child: InkWell(
          onTap: onTap,
          borderRadius: radius,
          child: Padding(padding: padding, child: child),
        ),
      ),
    );
  }
}
