import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../home/recommendation_gate_card.dart';
import '../me/me.dart';
import 'recommendation.dart';
import 'recommendation_controller.dart';
import 'recommendation_form.dart';
import 'recommendation_progress_card.dart';
import 'recommendation_result_card.dart';

/// Bloque principal de Inicio: según el estado muestra el bloqueo (menos de 5
/// favoritas), el formulario, el progreso, el resultado o el error.
class RecommendationSection extends ConsumerWidget {
  const RecommendationSection({super.key, required this.me});

  final Me me;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final flow = ref.watch(recommendationControllerProvider);
    final request = flow.request;

    if (request != null) {
      return switch (request.status) {
        RecommendationStatus.completed when request.recommendation != null =>
          RecommendationResultCard(
            requestId: request.requestId,
            movie: request.recommendation!,
            feedback: request.feedback,
            params: request.params,
          ),
        RecommendationStatus.completed ||
        RecommendationStatus.failed => const RecommendationFailedCard(),
        _ => RecommendationProgressCard(flow: flow),
      };
    }
    if (!me.canRequestRecommendation) return RecommendationGateCard(me: me);
    return const RecommendationForm();
  }
}
