class Movie {
  const Movie({
    required this.id,
    required this.title,
    this.posterPath,
    this.releaseDate = '',
  });

  factory Movie.fromJson(Map<String, dynamic> json) {
    final poster = json['poster_path'] as String?;
    return Movie(
      id: json['id'] as int,
      title: json['title'] as String,
      posterPath: (poster == null || poster.isEmpty) ? null : poster,
      releaseDate: json['release_date'] as String? ?? '',
    );
  }

  final int id;
  final String title;
  final String? posterPath;
  final String releaseDate;

  /// Año de estreno, o null si TMDB no informa una fecha válida.
  String? get year =>
      releaseDate.length >= 4 ? releaseDate.substring(0, 4) : null;
}

class Genre {
  const Genre({required this.id, required this.name});

  factory Genre.fromJson(Map<String, dynamic> json) =>
      Genre(id: json['id'] as int, name: json['name'] as String);

  final int id;
  final String name;
}
