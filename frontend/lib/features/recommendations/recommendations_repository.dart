import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'recommendation.dart';

class RecommendationsRepository {
  RecommendationsRepository(this._api);

  final ApiClient _api;

  /// Crea la solicitud (el backend responde 202 y la procesa el worker). Los
  /// errores llegan como [ApiException]: 422 con code not_enough_favorites, 400
  /// por parámetros inválidos, 503 si no se pudo encolar.
  Future<RecommendationRequest> create(RecommendationParams params) async {
    final json = await _api.post('/recommendations', body: params.toJson());
    try {
      return RecommendationRequest(
        requestId: json['request_id'] as String,
        status: RecommendationStatus.fromApi(json['status'] as String),
        createdAt: DateTime.now(),
      );
    } on TypeError {
      throw const ApiException.invalidResponse();
    } on FormatException {
      throw const ApiException.invalidResponse();
    }
  }

  Future<RecommendationRequest> get(String requestId) async {
    return _parse(await _api.get('/recommendations/$requestId'));
  }

  /// Historial del usuario, de la solicitud más reciente a la más antigua.
  Future<List<RecommendationRequest>> history() async {
    final json = await _api.get('/recommendations');
    try {
      return (json['requests'] as List<dynamic>)
          .map((e) => RecommendationRequest.fromJson(e as Map<String, dynamic>))
          .toList();
    } on TypeError {
      throw const ApiException.invalidResponse();
    } on FormatException {
      throw const ApiException.invalidResponse();
    }
  }

  /// Registra o cambia la opinión sobre la recomendación de la solicitud.
  Future<void> setFeedback(String requestId, {required bool interested}) async {
    await _api.put(
      '/recommendations/$requestId/feedback',
      body: {'interested': interested},
    );
  }

  /// Retira la opinión.
  Future<void> clearFeedback(String requestId) =>
      _api.delete('/recommendations/$requestId/feedback');

  RecommendationRequest _parse(Map<String, dynamic> json) {
    try {
      return RecommendationRequest.fromJson(json);
    } on TypeError {
      throw const ApiException.invalidResponse();
    } on FormatException {
      throw const ApiException.invalidResponse();
    }
  }
}

final recommendationsRepositoryProvider = Provider<RecommendationsRepository>(
  (ref) => RecommendationsRepository(ref.watch(apiClientProvider)),
);

/// Historial de recomendaciones. Se invalida cuando una solicitud termina.
final recommendationHistoryProvider =
    FutureProvider.autoDispose<List<RecommendationRequest>>(
      (ref) => ref.watch(recommendationsRepositoryProvider).history(),
    );
