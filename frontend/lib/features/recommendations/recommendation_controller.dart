import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../auth/auth_controller.dart';
import '../interests/interests_controller.dart';
import '../me/me_controller.dart';
import 'recommendation.dart';
import 'recommendations_repository.dart';

enum RecommendationError { network, invalidInput, notEnoughFavorites, generic }

/// Lo que Inicio muestra: el formulario (sin [request]), el progreso o el
/// resultado de la solicitud en curso.
class RecommendationFlow {
  const RecommendationFlow({
    this.request,
    this.submitting = false,
    this.error,
    this.connectionLost = false,
  });

  final RecommendationRequest? request;
  final bool submitting;
  final RecommendationError? error;

  /// Se perdió la conexión mientras se consultaba el estado (se puede reintentar).
  final bool connectionLost;

  RecommendationFlow copyWith({
    RecommendationRequest? request,
    bool? connectionLost,
  }) => RecommendationFlow(
    request: request ?? this.request,
    submitting: submitting,
    error: error,
    connectionLost: connectionLost ?? this.connectionLost,
  );
}

/// Pide una recomendación y consulta su estado (polling) hasta que termina.
///
/// - Al abrir la app retoma una solicitud que siga en curso: el estado sale del
///   historial del servidor, así que sobrevive a recargar la página.
/// - Si la sesión cambia (logout o token vencido) se reinicia todo.
/// - Ante fallos de red sigue intentando unas veces y después ofrece reintentar.
class RecommendationController extends Notifier<RecommendationFlow> {
  static const pollInterval = Duration(seconds: 2);
  static const maxPollFailures = 5;

  Timer? _timer;
  int _failures = 0;
  // Identifica cada "vida" del controlador: los callbacks asíncronos que llegan
  // tarde (tras un logout, por ejemplo) se descartan.
  int _generation = 0;

  @override
  RecommendationFlow build() {
    final signedIn = ref.watch(authControllerProvider) != null;
    final generation = ++_generation;
    ref.onDispose(() => _timer?.cancel());
    if (signedIn) {
      Future.microtask(() => _resume(generation));
    }
    return const RecommendationFlow();
  }

  bool _stale(int generation) => generation != _generation;

  Future<void> _resume(int generation) async {
    try {
      final history = await ref
          .read(recommendationsRepositoryProvider)
          .history();
      if (_stale(generation) || state.request != null) return;
      for (final request in history) {
        if (request.status.isActive) {
          state = RecommendationFlow(request: request);
          _startPolling();
          return;
        }
      }
    } on ApiException {
      // Sin historial no hay nada que retomar; el formulario sigue disponible.
    }
  }

  Future<void> submit(RecommendationParams params) => _create(params);

  /// Pide otra recomendación con los mismos criterios de una solicitud anterior
  /// ([params], los que guardó el servidor). Pasa por el flujo normal: el worker
  /// genera con Groq una película y una explicación nuevas. Mientras se crea, el
  /// resultado actual sigue en pantalla y, si falla, no se pierde.
  Future<void> repeat(RecommendationParams params) =>
      _create(params, keepCurrent: true);

  Future<void> _create(
    RecommendationParams params, {
    bool keepCurrent = false,
  }) async {
    // Una sola solicitud a la vez: ignora toques repetidos mientras se crea o se
    // procesa una.
    if (state.submitting || (state.request?.status.isActive ?? false)) return;
    final generation = _generation;
    final current = keepCurrent ? state.request : null;
    state = RecommendationFlow(request: current, submitting: true);
    try {
      final request = await ref
          .read(recommendationsRepositoryProvider)
          .create(params);
      if (_stale(generation)) return;
      state = RecommendationFlow(request: request);
      _startPolling();
    } on ApiException catch (e) {
      if (_stale(generation)) return;
      state = RecommendationFlow(request: current, error: _errorFor(e));
      if (e.code == 'not_enough_favorites') {
        // Las favoritas cambiaron desde otro lado: reflejarlo en el bloqueo.
        unawaited(
          ref
              .read(meControllerProvider.notifier)
              .refresh()
              .catchError((Object _) {}),
        );
      }
    }
  }

  RecommendationError _errorFor(ApiException e) {
    if (e.isNetworkError) return RecommendationError.network;
    if (e.code == 'not_enough_favorites') {
      return RecommendationError.notEnoughFavorites;
    }
    if (e.statusCode == 400) return RecommendationError.invalidInput;
    return RecommendationError.generic;
  }

  void _startPolling() {
    _failures = 0;
    _schedule();
  }

  void _schedule() {
    _timer?.cancel();
    _timer = Timer(pollInterval, _poll);
  }

  Future<void> _poll() async {
    final generation = _generation;
    final current = state.request;
    if (current == null || !current.status.isActive) return;
    try {
      final updated = await ref
          .read(recommendationsRepositoryProvider)
          .get(current.requestId);
      if (_stale(generation)) return;
      _failures = 0;
      state = state.copyWith(request: updated, connectionLost: false);
      if (updated.status.isActive) {
        _schedule();
      } else {
        ref.invalidate(recommendationHistoryProvider);
      }
    } on ApiException catch (e) {
      if (_stale(generation)) return;
      // 401: el cliente ya cerró la sesión y este controlador se reinicia.
      if (e.statusCode == 401) {
        return;
      }
      _failures++;
      if (_failures >= maxPollFailures) {
        state = state.copyWith(connectionLost: true);
      } else {
        _schedule();
      }
    }
  }

  /// Vuelve a consultar después de haber perdido la conexión.
  void resumeTracking() {
    if (state.request == null) return;
    state = state.copyWith(connectionLost: false);
    _startPolling();
  }

  /// Guarda la opinión sobre una recomendación (null la retira) y la refleja en
  /// el resultado en pantalla y en el historial. Si el backend falla, no cambia
  /// nada y el error llega a quien llamó.
  Future<void> setFeedback(String requestId, bool? interested) async {
    final repository = ref.read(recommendationsRepositoryProvider);
    if (interested == null) {
      await repository.clearFeedback(requestId);
    } else {
      await repository.setFeedback(requestId, interested: interested);
    }
    final current = state.request;
    if (current != null && current.requestId == requestId) {
      state = state.copyWith(request: current.withFeedback(interested));
    }
    ref.invalidate(recommendationHistoryProvider);
    // El backend refleja "me interesa" en la colección "Me interesa".
    ref.invalidate(interestsControllerProvider);
  }

  /// Descarta el resultado (o el error) y vuelve al formulario. No pide nada.
  /// Se ignora mientras se está creando una solicitud.
  void reset() {
    if (state.submitting) return;
    _timer?.cancel();
    state = const RecommendationFlow();
  }
}

final recommendationControllerProvider =
    NotifierProvider<RecommendationController, RecommendationFlow>(
      RecommendationController.new,
    );
