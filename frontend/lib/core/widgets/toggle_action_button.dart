import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Botón de dos estados (favorita, vista, "me interesa"). Sin activar es un
/// botón neutro con borde; activado se tiñe de [tone], engrosa el borde y
/// cambia el icono, así el estado se lee sin ambigüedad ni depender solo del
/// color.
class ToggleActionButton extends StatelessWidget {
  const ToggleActionButton({
    super.key,
    required this.label,
    required this.icon,
    required this.selected,
    required this.onPressed,
    this.selectedIcon,
    this.tone = AppColors.accent,
  });

  final String label;
  final IconData icon;
  final IconData? selectedIcon;
  final bool selected;
  final VoidCallback? onPressed;
  final Color tone;

  @override
  Widget build(BuildContext context) {
    return Semantics(
      toggled: selected,
      child: OutlinedButton.icon(
        icon: Icon(
          selected ? (selectedIcon ?? icon) : icon,
          size: 20,
          color: selected ? tone : null,
        ),
        label: Text(label),
        onPressed: onPressed,
        style: OutlinedButton.styleFrom(
          backgroundColor: selected ? tone.withValues(alpha: 0.2) : null,
          side: BorderSide(
            color: selected ? tone : AppColors.border,
            width: selected ? 1.5 : 1,
          ),
        ),
      ),
    );
  }
}
