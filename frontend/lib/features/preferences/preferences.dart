/// Preferencias cinematográficas del usuario. Los géneros son IDs de TMDB.
class Preferences {
  const Preferences({
    this.favoriteGenreIds = const {},
    this.avoidedGenreIds = const {},
    this.tasteDescription = '',
  });

  factory Preferences.fromJson(Map<String, dynamic> json) => Preferences(
    favoriteGenreIds: (json['favorite_genre_ids'] as List<dynamic>)
        .cast<int>()
        .toSet(),
    avoidedGenreIds: (json['avoided_genre_ids'] as List<dynamic>)
        .cast<int>()
        .toSet(),
    tasteDescription: json['taste_description'] as String,
  );

  final Set<int> favoriteGenreIds;
  final Set<int> avoidedGenreIds;
  final String tasteDescription;

  Map<String, dynamic> toJson() => {
    'favorite_genre_ids': favoriteGenreIds.toList(),
    'avoided_genre_ids': avoidedGenreIds.toList(),
    'taste_description': tasteDescription,
  };
}
