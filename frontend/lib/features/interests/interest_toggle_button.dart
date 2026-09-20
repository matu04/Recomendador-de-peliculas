import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/toggle_action_button.dart';
import '../../l10n/app_localizations.dart';
import '../movies/movie.dart';
import 'interests_controller.dart';

/// Alterna "Me interesa" en la ficha: la película que el usuario quiere ver o
/// explorar. Es independiente de favorita y de vista. En azul, el color de
/// apoyo, para distinguirla de esas dos (naranja) de un vistazo. El estado sale
/// de la colección guardada, así que es el correcto al volver a abrir la ficha.
class InterestToggleButton extends ConsumerWidget {
  const InterestToggleButton({super.key, required this.movie});

  final Movie movie;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final interested =
        (ref.watch(interestsControllerProvider).value ?? const []).any(
          (i) => i.tmdbMovieId == movie.id,
        );

    return ToggleActionButton(
      key: const Key('detail_interest_button'),
      icon: Icons.bookmark_border_rounded,
      selectedIcon: Icons.bookmark_rounded,
      selected: interested,
      tone: AppColors.link,
      label: interested
          ? l10n.detailRemoveInterested
          : l10n.detailMarkInterested,
      onPressed: () async {
        final controller = ref.read(interestsControllerProvider.notifier);
        final messenger = ScaffoldMessenger.of(context);
        try {
          await (interested
              ? controller.remove(movie.id)
              : controller.add(movie));
        } on Object {
          messenger.showSnackBar(
            SnackBar(content: Text(l10n.favoriteChangeError)),
          );
        }
      },
    );
  }
}
