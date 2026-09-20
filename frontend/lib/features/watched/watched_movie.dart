/// Película vista por el usuario, con su puntuación opcional (1 a 5).
class WatchedMovie {
  const WatchedMovie({
    required this.tmdbMovieId,
    required this.title,
    this.posterPath,
    this.rating,
  });

  factory WatchedMovie.fromJson(Map<String, dynamic> json) => WatchedMovie(
    tmdbMovieId: json['tmdb_movie_id'] as int,
    title: json['title'] as String,
    posterPath: json['poster_path'] as String?,
    rating: json['rating'] as int?,
  );

  final int tmdbMovieId;
  final String title;
  final String? posterPath;

  /// null: vista pero sin puntuar.
  final int? rating;

  WatchedMovie withoutRating() => WatchedMovie(
    tmdbMovieId: tmdbMovieId,
    title: title,
    posterPath: posterPath,
  );
}
