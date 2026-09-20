import 'package:flutter/material.dart';

/// Paleta de Movienight: cine nocturno. Azul marino como base, crema para el
/// texto, naranja para lo que se puede o se debe tocar (acciones principales,
/// selecciones, puntuaciones) y azul como acento de apoyo.
abstract final class AppColors {
  // Superficies: variaciones del azul marino de la marca (#0A1929).
  static const background = Color(0xFF0A1929);
  static const surface = Color(0xFF102338);
  static const surfaceElevated = Color(0xFF162E48);
  static const border = Color(0xFF244460);

  /// Azul de apoyo (enlaces, foco, estados informativos). No compite con el
  /// naranja: nunca se usa para acciones principales.
  static const primary = Color(0xFF3485E8);

  /// Variante clara del azul para texto e iconos sobre superficies oscuras
  /// (el azul base queda justo de contraste como texto pequeño).
  static const link = Color(0xFF7DB2F5);

  /// Naranja cálido de la marca: acciones principales, selección y estrellas.
  /// El texto sobre él es azul marino (≈6,4:1); con blanco no alcanzaría.
  static const accent = Color(0xFFF47735);
  static const onAccent = Color(0xFF0A1929);

  /// Naranja tostado: complemento para estados de rechazo (géneros a evitar,
  /// "No me interesa") y para el pulsado del naranja principal.
  static const accentDeep = Color(0xFFC84B1F);

  /// Fondo de un elemento seleccionado (chip, segmento): naranja muy tenue ya
  /// mezclado con el azul marino, opaco para que se vea igual sobre cualquier
  /// superficie.
  static final accentSelected = Color.alphaBlend(
    accent.withValues(alpha: 0.2),
    background,
  );

  /// Crema cálido: texto principal y detalles destacados.
  static const cream = Color(0xFFF5E8D7);
  static const textPrimary = cream;
  static const textSecondary = Color(0xFFB4BDC8);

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
  static const xxxl = 48.0;
}

abstract final class AppRadius {
  static const sm = 8.0;
  static const md = 12.0;
  static const lg = 16.0;
  static const xl = 24.0;
  static const pill = 999.0;
}

abstract final class AppBreakpoints {
  /// A partir de este ancho se usa la barra superior de escritorio en vez de
  /// la navegación inferior de móvil.
  static const wide = 720.0;

  /// Ancho máximo del contenido: evita líneas kilométricas y espacios vacíos.
  static const contentMaxWidth = 1040.0;
}

/// Tamaños de los logos de marca según dónde se muestren.
abstract final class AppBrandSizes {
  static const principalAuth = 260.0;
  static const principalAuthCompact = 150.0;
  static const horizontalHeader = 60.0;
  static const isotipoHeader = 40.0;
}
