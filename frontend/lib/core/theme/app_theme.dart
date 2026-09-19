import 'package:flutter/material.dart';

/// Tema inicial. La semilla sale del theme_color público de Instant; la guía
/// visual completa se aplica más adelante.
abstract final class AppTheme {
  static const seedColor = Color(0xFF667EEA);

  static ThemeData get light => ThemeData(
    useMaterial3: true,
    colorSchemeSeed: seedColor,
    brightness: Brightness.light,
  );
}
