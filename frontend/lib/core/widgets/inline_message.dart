import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

enum MessageTone { error, warning, info }

/// Mensaje breve dentro de una pantalla o formulario (error de validación,
/// conexión perdida, aviso). El icono refuerza el color: nunca lo reemplaza.
class InlineMessage extends StatelessWidget {
  const InlineMessage(this.message, {super.key, this.tone = MessageTone.error});

  final String message;
  final MessageTone tone;

  @override
  Widget build(BuildContext context) {
    final (color, icon) = switch (tone) {
      MessageTone.error => (AppColors.error, Icons.error_outline_rounded),
      MessageTone.warning => (AppColors.warning, Icons.wifi_off_rounded),
      MessageTone.info => (AppColors.link, Icons.info_outline_rounded),
    };
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(
        horizontal: AppSpacing.md,
        vertical: AppSpacing.md,
      ),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(AppRadius.md),
        border: Border.all(color: color.withValues(alpha: 0.5)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 18, color: color),
          const SizedBox(width: AppSpacing.sm),
          Expanded(
            child: Text(
              message,
              style: Theme.of(context).textTheme.bodyMedium
                  ?.copyWith(color: AppColors.textPrimary),
            ),
          ),
        ],
      ),
    );
  }
}
