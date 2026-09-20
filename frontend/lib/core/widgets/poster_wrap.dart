import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Grilla de pósters que se adapta al ancho disponible: el número de columnas
/// sale de [minItemWidth] y cada elemento se estira para llenar la fila. Es un
/// `Wrap` (no un `GridView`) para que cada elemento tenga su altura natural,
/// con título de una o dos líneas, sin fijar una proporción rígida.
class PosterWrap extends StatelessWidget {
  const PosterWrap({
    super.key,
    required this.children,
    this.minItemWidth = 140,
    this.maxColumns = 6,
    this.spacing = AppSpacing.lg,
  });

  final List<Widget> children;
  final double minItemWidth;
  final int maxColumns;
  final double spacing;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final available = constraints.maxWidth;
        final columns = ((available + spacing) / (minItemWidth + spacing))
            .floor()
            .clamp(2, maxColumns);
        final width = (available - spacing * (columns - 1)) / columns;
        return Wrap(
          spacing: spacing,
          runSpacing: spacing,
          children: [
            for (final child in children) SizedBox(width: width, child: child),
          ],
        );
      },
    );
  }
}
