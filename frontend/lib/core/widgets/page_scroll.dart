import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Lista desplazable con el contenido centrado y con un ancho máximo razonable:
/// en pantallas anchas no queda un vacío enorme a los lados ni líneas
/// interminables, y la barra de desplazamiento sigue en el borde de la ventana.
class PageScroll extends StatelessWidget {
  const PageScroll({
    super.key,
    required this.children,
    this.maxWidth = AppBreakpoints.contentMaxWidth,
  });

  final List<Widget> children;
  final double maxWidth;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final gutter = constraints.maxWidth < AppBreakpoints.wide
            ? AppSpacing.lg
            : AppSpacing.xxl;
        final horizontal =
            gutter +
            math.max(0.0, (constraints.maxWidth - maxWidth) / 2 - gutter);
        return ListView(
          padding: EdgeInsets.symmetric(
            horizontal: horizontal,
            vertical: AppSpacing.xl,
          ),
          children: children,
        );
      },
    );
  }
}
