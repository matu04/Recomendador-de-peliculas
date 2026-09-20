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

/// Estado de la explicación en el idioma pedido.
enum ReasoningStatus {
  /// [RecommendedMovie.reasoning] ya está en el idioma pedido.
  ready,

  /// Se está traduciendo: todavía no hay texto en ese idioma.
  pending,

  /// No se pudo traducir; el servidor lo reintenta pasado un tiempo.
  failed;

  static ReasoningStatus fromApi(String? value) => switch (value) {
    'PENDING' => pending,
    'FAILED' => failed,
    _ => ready,
  };
}

/// Película recomendada: snapshot mínimo más la explicación personalizada.
class RecommendedMovie {
  const RecommendedMovie({
    required this.tmdbMovieId,
    required this.title,
    required this.reasoning,
    this.posterPath,
    this.reasoningLanguage,
    this.reasoningStatus = ReasoningStatus.ready,
  });

  factory RecommendedMovie.fromJson(Map<String, dynamic> json) =>
      RecommendedMovie(
        tmdbMovieId: json['tmdb_movie_id'] as int,
        title: json['title'] as String,
        posterPath: json['poster_path'] as String?,
        reasoning: json['reasoning'] as String,
        reasoningLanguage: json['reasoning_language'] as String?,
        reasoningStatus: ReasoningStatus.fromApi(
          json['translation_status'] as String?,
        ),
      );

  final int tmdbMovieId;
  final String title;
  final String? posterPath;

  /// Vacía si se pidió otro idioma y aún no está traducida (ver [reasoningStatus]).
  final String reasoning;

  /// Idioma de [reasoning] ("es" o "en"); null si el servidor no lo informa.
  final String? reasoningLanguage;
  final ReasoningStatus reasoningStatus;

  /// La explicación ya está lista en [language]: se puede mostrar sin consultar.
  bool hasReasoningIn(String language) =>
      reasoningStatus == ReasoningStatus.ready &&
      reasoning.isNotEmpty &&
      reasoningLanguage == language;
}

/// De dónde sale la explicación que se muestra: la solicitud (para pedirla en
/// otro idioma) y la recomendación tal como llegó. [repeatParams] son los
/// criterios de esa solicitud cuando la pantalla ofrece repetirlos.
class ReasoningSource {
  const ReasoningSource({
    required this.requestId,
    required this.movie,
    this.repeatParams,
  });

  final String requestId;
  final RecommendedMovie movie;
  final RecommendationParams? repeatParams;
}

class RecommendationRequest {
  const RecommendationRequest({
    required this.requestId,
    required this.status,
    required this.createdAt,
    this.attempts = 0,
    this.recommendation,
    this.feedback,
    this.params,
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
        feedback: json['feedback'] as bool?,
        params: json['params'] == null
            ? null
            : RecommendationParams.fromJson(
                json['params'] as Map<String, dynamic>,
              ),
      );

  final String requestId;
  final RecommendationStatus status;
  final int attempts;
  final DateTime createdAt;
  final RecommendedMovie? recommendation;

  /// Opinión del usuario: true "me interesa", false "no me interesa", null sin
  /// opinión.
  final bool? feedback;

  /// Los criterios con que se pidió, tal como los guardó el servidor. Sirven para
  /// repetirlos; null si el servidor no los informó (por ejemplo, al crearla).
  final RecommendationParams? params;

  /// La misma solicitud con otra opinión (null la retira).
  RecommendationRequest withFeedback(bool? value) => RecommendationRequest(
    requestId: requestId,
    status: status,
    attempts: attempts,
    createdAt: createdAt,
    recommendation: recommendation,
    feedback: value,
    params: params,
  );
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

  /// Lee los criterios que devuelve el servidor: "" significa "sin preferencia".
  factory RecommendationParams.fromJson(Map<String, dynamic> json) {
    String? optional(Object? value) =>
        value is String && value.isNotEmpty ? value : null;
    return RecommendationParams(
      mood: optional(json['mood']),
      duration: optional(json['duration']),
      note: (json['note'] as String?) ?? '',
      locale: optional(json['locale']) ?? 'es',
    );
  }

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
