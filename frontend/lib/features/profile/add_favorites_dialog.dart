import 'package:flutter/material.dart';

import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';
import '../movies/movie_search_picker.dart';

/// Búsqueda para agregar (o quitar) favoritas sin volver al onboarding: pantalla
/// completa en móvil y diálogo en escritorio. Los cambios se guardan al instante.
Future<void> showAddFavoritesDialog(BuildContext context) {
  final size = MediaQuery.sizeOf(context);
  const view = _AddFavoritesView();
  return showDialog<void>(
    context: context,
    builder: (_) => size.width < AppBreakpoints.wide
        ? const Dialog.fullscreen(child: view)
        : Dialog(
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxWidth: 860,
                maxHeight: size.height * 0.9,
              ),
              child: view,
            ),
          ),
  );
}

class _AddFavoritesView extends StatelessWidget {
  const _AddFavoritesView();

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(
            AppSpacing.xl,
            AppSpacing.md,
            AppSpacing.sm,
            0,
          ),
          child: Row(
            children: [
              Expanded(
                child: Text(
                  l10n.addFavoritesTitle,
                  style: Theme.of(context).textTheme.headlineSmall,
                ),
              ),
              IconButton(
                key: const Key('add_favorites_close'),
                tooltip: l10n.detailClose,
                icon: const Icon(Icons.close),
                onPressed: () => Navigator.of(context).pop(),
              ),
            ],
          ),
        ),
        const Expanded(
          child: SingleChildScrollView(
            padding: EdgeInsets.fromLTRB(
              AppSpacing.xl,
              AppSpacing.md,
              AppSpacing.xl,
              AppSpacing.xl,
            ),
            child: MovieSearchPicker(),
          ),
        ),
      ],
    );
  }
}
