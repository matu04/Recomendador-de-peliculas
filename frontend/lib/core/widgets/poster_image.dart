import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Base de los pósters. Por defecto es relativa: nginx sirve /img y pide la
/// imagen al CDN público de TMDB, así el navegador nunca habla con TMDB.
const imageBaseUrl = String.fromEnvironment(
  'IMAGE_BASE_URL',
  defaultValue: '/img',
);

enum PosterSize { w185, w342, w500 }

/// URL del póster, o null si la película no tiene.
String? posterUrl(String? posterPath, PosterSize size) {
  if (posterPath == null || posterPath.isEmpty) return null;
  return '$imageBaseUrl/${size.name}$posterPath';
}

/// Póster con proporción 2:3. Sin póster (o si falla la carga) muestra un
/// marcador con un icono, para que el diseño no cambie.
class PosterImage extends StatelessWidget {
  const PosterImage({
    super.key,
    required this.posterPath,
    this.size = PosterSize.w342,
    this.radius = AppRadius.md,
    this.border,
    this.elevated = false,
  });

  final String? posterPath;
  final PosterSize size;
  final double radius;

  /// Borde dibujado sobre el póster (no ocupa espacio propio: el póster no se
  /// encoge). Sirve para marcar selección o dar contorno sobre fondos oscuros.
  final BorderSide? border;

  /// Sombra profunda para pósters protagonistas (resultado, ficha).
  final bool elevated;

  @override
  Widget build(BuildContext context) {
    final url = posterUrl(posterPath, size);
    final borderRadius = BorderRadius.circular(radius);
    final poster = ClipRRect(
      borderRadius: borderRadius,
      child: AspectRatio(
        aspectRatio: 2 / 3,
        child: url == null
            ? const _PosterPlaceholder()
            : Image.network(
                url,
                fit: BoxFit.cover,
                loadingBuilder: (context, child, progress) =>
                    progress == null ? child : const _PosterPlaceholder(),
                errorBuilder: (context, error, stack) =>
                    const _PosterPlaceholder(),
              ),
      ),
    );
    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: borderRadius,
        boxShadow: elevated
            ? [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.45),
                  blurRadius: 24,
                  offset: const Offset(0, 10),
                ),
              ]
            : null,
      ),
      child: DecoratedBox(
        position: DecorationPosition.foreground,
        decoration: BoxDecoration(
          borderRadius: borderRadius,
          border: Border.fromBorderSide(border ?? BorderSide.none),
        ),
        child: poster,
      ),
    );
  }
}

class _PosterPlaceholder extends StatelessWidget {
  const _PosterPlaceholder();

  @override
  Widget build(BuildContext context) {
    return const DecoratedBox(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [AppColors.surfaceElevated, AppColors.surface],
        ),
      ),
      child: Center(
        child: Icon(
          Icons.movie_outlined,
          size: 32,
          color: AppColors.textSecondary,
        ),
      ),
    );
  }
}
