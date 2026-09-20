import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation.dart';
import 'recommendations_repository.dart';

/// Explicación de una recomendación en el idioma actual de la interfaz.
///
/// Si ya llegó en ese idioma se muestra tal cual. Si no, se pide al servidor, que
/// la traduce una sola vez y la guarda. Mientras se traduce se muestra un aviso
/// (nunca el texto en el otro idioma) y el resto de la pantalla sigue disponible.
class RecommendationReasoning extends ConsumerWidget {
  const RecommendationReasoning({
    super.key,
    required this.source,
    required this.textKey,
    this.style,
  });

  final ReasoningSource source;

  /// Clave del texto de la explicación, para que las pantallas lo identifiquen.
  final Key textKey;
  final TextStyle? style;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final language = Localizations.localeOf(context).languageCode;
    if (source.movie.hasReasoningIn(language)) {
      return Text(source.movie.reasoning, key: textKey, style: style);
    }

    final key = (source.requestId, language);
    final translated = ref.watch(recommendationReasoningProvider(key));
    return translated.when(
      loading: () => const _ReasoningNotice(translating: true),
      error: (_, _) => _ReasoningNotice(
        translating: false,
        onRetry: () => ref.invalidate(recommendationReasoningProvider(key)),
      ),
      data: (movie) {
        if (movie.hasReasoningIn(language)) {
          return Text(movie.reasoning, key: textKey, style: style);
        }
        return _ReasoningNotice(
          translating: movie.reasoningStatus == ReasoningStatus.pending,
          onRetry: () => ref.invalidate(recommendationReasoningProvider(key)),
        );
      },
    );
  }
}

class _ReasoningNotice extends StatelessWidget {
  const _ReasoningNotice({required this.translating, this.onRetry});

  final bool translating;
  final VoidCallback? onRetry;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    if (translating) {
      return Row(
        key: const Key('reasoning_translating'),
        children: [
          const SizedBox(
            width: 16,
            height: 16,
            child: CircularProgressIndicator(strokeWidth: 2),
          ),
          const SizedBox(width: AppSpacing.md),
          Flexible(
            child: Text(
              l10n.recoReasoningTranslating,
              style: text.bodyMedium?.copyWith(color: AppColors.textSecondary),
            ),
          ),
        ],
      );
    }
    return Column(
      key: const Key('reasoning_failed'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          l10n.recoReasoningFailed,
          style: text.bodyMedium?.copyWith(color: AppColors.textSecondary),
        ),
        if (onRetry != null)
          TextButton(onPressed: onRetry, child: Text(l10n.retryButton)),
      ],
    );
  }
}
