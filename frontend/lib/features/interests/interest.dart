/// Película guardada en "Me interesa": una que el usuario quiere ver o explorar.
/// No es lo mismo que una favorita (le gusta especialmente) ni que una vista.
class Interest {
  const Interest({
    required this.tmdbMovieId,
    required this.title,
    required this.createdAt,
    this.posterPath,
  });

  factory Interest.fromJson(Map<String, dynamic> json) => Interest(
    tmdbMovieId: json['tmdb_movie_id'] as int,
    title: json['title'] as String,
    posterPath: json['poster_path'] as String?,
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final int tmdbMovieId;
  final String title;
  final String? posterPath;
  final DateTime createdAt;
}
