import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/toggle_action_button.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation_controller.dart';

/// Feedback binario sobre una recomendación: "Me interesa" / "No me interesa".
/// Tocar la opción ya elegida retira la opinión; tocar la otra la cambia. No pide
/// ninguna explicación. Las claves llevan el sufijo `_interested` y
/// `_not_interested`.
class FeedbackButtons extends ConsumerWidget {
  const FeedbackButtons({
    super.key,
    required this.requestId,
    required this.feedback,
    this.compact = false,
  });

  final String requestId;
  final bool? feedback;

  /// Solo iconos (para filas del historial).
  final bool compact;

  Future<void> _choose(BuildContext context, WidgetRef ref, bool value) async {
    final messenger = ScaffoldMessenger.of(context);
    final message = AppLocalizations.of(context).favoriteChangeError;
    try {
      await ref
          .read(recommendationControllerProvider.notifier)
          .setFeedback(requestId, feedback == value ? null : value);
    } on Object {
      messenger.showSnackBar(SnackBar(content: Text(message)));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final options = [
      (
        value: true,
        keySuffix: 'interested',
        label: l10n.feedbackInterested,
        icon: Icons.thumb_up_outlined,
        selectedIcon: Icons.thumb_up,
      ),
      (
        value: false,
        keySuffix: 'not_interested',
        label: l10n.feedbackNotInterested,
        icon: Icons.thumb_down_outlined,
        selectedIcon: Icons.thumb_down,
      ),
    ];

    if (compact) {
      return Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (final o in options)
            IconButton(
              key: Key('history_${requestId}_feedback_${o.keySuffix}'),
              tooltip: o.label,
              visualDensity: VisualDensity.compact,
              isSelected: feedback == o.value,
              icon: Icon(o.icon),
              selectedIcon: Icon(
                o.selectedIcon,
                color: o.value ? AppColors.accent : AppColors.accentDeep,
              ),
              onPressed: () => _choose(context, ref, o.value),
            ),
        ],
      );
    }

    return Wrap(
      spacing: AppSpacing.md,
      runSpacing: AppSpacing.sm,
      children: [
        for (final o in options)
          ToggleActionButton(
            key: Key('feedback_${o.keySuffix}'),
            label: o.label,
            icon: o.icon,
            selectedIcon: o.selectedIcon,
            selected: feedback == o.value,
            // Interés en naranja; falta de interés en naranja tostado.
            tone: o.value ? AppColors.accent : AppColors.accentDeep,
            onPressed: () => _choose(context, ref, o.value),
          ),
      ],
    );
  }
}
