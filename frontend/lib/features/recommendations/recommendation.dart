/// Estados de una solicitud, tal como los persiste el backend.
enum RecommendationStatus {
  pending,
  processing,
  retrying,
  completed,
  failed;

  static RecommendationStatus fromApi(String value) => switch (value) {
    'PENDING' => pending,
    'PROCESSING' => processing,
    'RETRYING' => retrying,
    'COMPLETED' => completed,
    'FAILED' => failed,
    _ => throw FormatException('estado desconocido: $value'),
  };

  /// Sigue en curso: hay que seguir consultando.
  bool get isActive =>
      this == pending || this == processing || this == retrying;
}

/// Película recomendada: snapshot mínimo más la explicación personalizada.
class RecommendedMovie {
  const RecommendedMovie({
    required this.tmdbMovieId,
    required this.title,
    required this.reasoning,
    this.posterPath,
  });

  factory RecommendedMovie.fromJson(Map<String, dynamic> json) =>
      RecommendedMovie(
        tmdbMovieId: json['tmdb_movie_id'] as int,
        title: json['title'] as String,
        posterPath: json['poster_path'] as String?,
        reasoning: json['reasoning'] as String,
      );

  final int tmdbMovieId;
  final String title;
  final String? posterPath;
  final String reasoning;
}

class RecommendationRequest {
  const RecommendationRequest({
    required this.requestId,
    required this.status,
    required this.createdAt,
    this.attempts = 0,
    this.recommendation,
  });

  factory RecommendationRequest.fromJson(Map<String, dynamic> json) =>
      RecommendationRequest(
        requestId: json['request_id'] as String,
        status: RecommendationStatus.fromApi(json['status'] as String),
        attempts: json['attempts'] as int,
        createdAt: DateTime.parse(json['created_at'] as String),
        recommendation: json['recommendation'] == null
            ? null
            : RecommendedMovie.fromJson(
                json['recommendation'] as Map<String, dynamic>,
              ),
      );

  final String requestId;
  final RecommendationStatus status;
  final int attempts;
  final DateTime createdAt;
  final RecommendedMovie? recommendation;
}

/// Parámetros opcionales de una solicitud. [mood] y [duration] son valores de
/// una lista cerrada que valida el backend; [note] es texto libre (hasta 300).
class RecommendationParams {
  const RecommendationParams({
    this.mood,
    this.duration,
    this.note = '',
    this.locale = 'es',
  });

  final String? mood;
  final String? duration;
  final String note;
  final String locale;

  Map<String, dynamic> toJson() => {
    'locale': locale,
    if (mood != null) 'mood': mood,
    if (duration != null) 'duration': duration,
    if (note.trim().isNotEmpty) 'note': note.trim(),
  };
}
