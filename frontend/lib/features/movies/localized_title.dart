import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'movies_repository.dart';

/// Título de una película guardada en el idioma de la interfaz. Mientras se
/// consulta a TMDB, o si no hay título disponible, se usa [savedTitle] (el que
/// se guardó al registrarla): nunca queda vacío.
String localizedTitle(
  BuildContext context,
  WidgetRef ref, {
  required int movieId,
  required String savedTitle,
}) {
  final language = Localizations.localeOf(context).languageCode;
  final title = ref
      .watch(movieTitleProvider((movieId, language)))
      .asData
      ?.value;
  return title == null || title.trim().isEmpty ? savedTitle : title;
}
