import 'package:flutter/material.dart';

/// Paleta cinematográfica oscura: azul marino como base, azul como color
/// principal y naranja reservado para la acción destacada (pedir recomendación).
abstract final class AppColors {
  static const background = Color(0xFF081522);
  static const surface = Color(0xFF102437);
  static const surfaceElevated = Color(0xFF173149);
  static const border = Color(0xFF244057);

  /// Azul de acento (enlaces, selección, iconos activos).
  static const primary = Color(0xFF3485E8);

  /// Azul de los botones rellenos: un tono más profundo para que el texto
  /// blanco cumpla el contraste mínimo (≈4,8:1).
  static const primaryStrong = Color(0xFF2B72CF);

  /// Naranja de la acción principal. El texto sobre él es azul marino oscuro
  /// (≈6,5:1); con texto blanco no alcanzaría el contraste.
  static const accent = Color(0xFFF47735);
  static const onAccent = Color(0xFF081522);

  static const textPrimary = Color(0xFFF5F7FA);
  static const textSecondary = Color(0xFFA9B8C8);

  static const success = Color(0xFF3DBE8B);
  static const warning = Color(0xFFF2B84B);
  static const error = Color(0xFFEF6B6B);
}

abstract final class AppSpacing {
  static const xs = 4.0;
  static const sm = 8.0;
  static const md = 12.0;
  static const lg = 16.0;
  static const xl = 24.0;
  static const xxl = 32.0;
}

abstract final class AppRadius {
  static const sm = 8.0;
  static const md = 12.0;
  static const lg = 16.0;
}

abstract final class AppBreakpoints {
  /// A partir de este ancho se usa la navegación lateral en vez de la inferior.
  static const wide = 720.0;

  /// Ancho máximo del contenido: evita líneas kilométricas y espacios vacíos.
  static const contentMaxWidth = 1040.0;
}
