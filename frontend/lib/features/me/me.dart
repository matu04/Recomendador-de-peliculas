/// Estado propio del usuario que calcula el backend (GET /me). Con él la app
/// decide si lleva al usuario al onboarding o a Inicio, y si puede pedir
/// recomendaciones.
class Me {
  const Me({
    required this.id,
    required this.username,
    required this.favoritesCount,
    required this.minFavorites,
    required this.hasPreferences,
    required this.canRequestRecommendation,
    required this.onboardingCompleted,
  });

  factory Me.fromJson(Map<String, dynamic> json) => Me(
    id: json['id'] as String,
    username: json['username'] as String,
    favoritesCount: json['favorites_count'] as int,
    minFavorites: json['min_favorites'] as int,
    hasPreferences: json['has_preferences'] as bool,
    canRequestRecommendation: json['can_request_recommendation'] as bool,
    onboardingCompleted: json['onboarding_completed'] as bool,
  );

  final String id;
  final String username;
  final int favoritesCount;
  final int minFavorites;
  final bool hasPreferences;
  final bool canRequestRecommendation;
  final bool onboardingCompleted;

  int get missingFavorites =>
      (minFavorites - favoritesCount).clamp(0, minFavorites);
}
