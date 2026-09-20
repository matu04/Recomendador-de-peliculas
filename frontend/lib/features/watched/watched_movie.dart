/// Película vista por el usuario, con su puntuación opcional (1 a 5).
class WatchedMovie {
  const WatchedMovie({
    required this.tmdbMovieId,
    required this.title,
    this.posterPath,
    this.rating,
    this.createdAt,
  });

  factory WatchedMovie.fromJson(Map<String, dynamic> json) => WatchedMovie(
    tmdbMovieId: json['tmdb_movie_id'] as int,
    title: json['title'] as String,
    posterPath: json['poster_path'] as String?,
    rating: json['rating'] as int?,
    createdAt: json['created_at'] == null
        ? null
        : DateTime.parse(json['created_at'] as String),
  );

  final int tmdbMovieId;
  final String title;
  final String? posterPath;

  /// null: vista pero sin puntuar.
  final int? rating;

  /// Cuándo se marcó como vista por primera vez. Puntuar o quitar la nota no lo
  /// cambia: sirve para ordenar sin que los elementos salten de lugar.
  final DateTime? createdAt;

  WatchedMovie withoutRating() => WatchedMovie(
    tmdbMovieId: tmdbMovieId,
    title: title,
    posterPath: posterPath,
    createdAt: createdAt,
  );
}
