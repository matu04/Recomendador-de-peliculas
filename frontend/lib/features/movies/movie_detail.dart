import 'movie.dart';

/// Ficha de una película (GET /movies/{id}). [trailerKey] es el id de YouTube
/// del tráiler, o null si TMDB no tiene uno utilizable.
class MovieDetail {
  const MovieDetail({
    required this.id,
    required this.title,
    required this.overview,
    required this.releaseDate,
    required this.runtime,
    required this.genres,
    this.posterPath,
    this.trailerKey,
  });

  factory MovieDetail.fromJson(Map<String, dynamic> json) {
    final poster = json['poster_path'] as String?;
    final trailer = json['trailer'] as Map<String, dynamic>?;
    return MovieDetail(
      id: json['id'] as int,
      title: json['title'] as String,
      overview: json['overview'] as String? ?? '',
      posterPath: (poster == null || poster.isEmpty) ? null : poster,
      releaseDate: json['release_date'] as String? ?? '',
      runtime: json['runtime'] as int? ?? 0,
      genres: (json['genres'] as List<dynamic>)
          .map((e) => Genre.fromJson(e as Map<String, dynamic>))
          .toList(),
      trailerKey: trailer?['key'] as String?,
    );
  }

  final int id;
  final String title;
  final String overview;
  final String? posterPath;
  final String releaseDate;

  /// Minutos; 0 si TMDB no informa la duración.
  final int runtime;
  final List<Genre> genres;
  final String? trailerKey;

  String? get year =>
      releaseDate.length >= 4 ? releaseDate.substring(0, 4) : null;
}
