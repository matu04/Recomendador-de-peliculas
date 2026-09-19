class Favorite {
  const Favorite({
    required this.tmdbMovieId,
    required this.title,
    this.posterPath,
  });

  factory Favorite.fromJson(Map<String, dynamic> json) => Favorite(
    tmdbMovieId: json['tmdb_movie_id'] as int,
    title: json['title'] as String,
    posterPath: json['poster_path'] as String?,
  );

  final int tmdbMovieId;
  final String title;
  final String? posterPath;
}
