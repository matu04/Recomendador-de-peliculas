import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../features/movies/movies_repository.dart';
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
///
/// Es el único lugar que decide qué póster se ve: con [movieId] se muestra el
/// original en inglés (el idioma de la interfaz no cambia el póster), pedido a la
/// API y guardado mientras dure la sesión. Mientras se resuelve se ve el marcador;
/// si la API no puede darlo se usa [posterPath] (el guardado), para que la
/// película no quede sin imagen. Sin [movieId] se usa [posterPath] tal cual.
class PosterImage extends ConsumerWidget {
  const PosterImage({
    super.key,
    required this.movieId,
    required this.posterPath,
    this.size = PosterSize.w342,
    this.radius = AppRadius.md,
    this.border,
    this.elevated = false,
  });

  final int? movieId;
  final String? posterPath;
  final PosterSize size;
  final double radius;

  /// Borde dibujado sobre el póster (no ocupa espacio propio: el póster no se
  /// encoge). Sirve para marcar selección o dar contorno sobre fondos oscuros.
  final BorderSide? border;

  /// Sombra profunda para pósters protagonistas (resultado, ficha).
  final bool elevated;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final id = movieId;
    final resolving = id == null ? null : ref.watch(englishPosterProvider(id));
    final path = resolving == null
        ? posterPath
        : resolving.when(
            data: (english) => english ?? posterPath,
            error: (_, _) => posterPath,
            loading: () => null,
          );
    final url = posterUrl(path, size);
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
