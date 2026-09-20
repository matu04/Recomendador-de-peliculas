import 'package:flutter/material.dart';

/// Lo que dura el desplazamiento suave hacia el bloque de recomendación.
const sectionRevealDuration = Duration(milliseconds: 350);

/// Lleva el borde superior del bloque de recomendación a la vista, con un
/// desplazamiento animado, y espera a que termine. Si ya se ve, no se mueve.
///
/// Se usa ANTES de cambiar el contenido del bloque (formulario, progreso,
/// resultado), que tienen alturas muy distintas: Flutter no compensa el scroll
/// cuando cambia la altura de algo que queda por encima de lo que se está viendo,
/// así que en un celular el contenido de abajo pasaba de golpe a ocupar la pantalla.
/// Con el borde superior ya a la vista, el cambio ocurre donde el usuario está mirando.
///
/// [context] debe ser el de un widget cuyo borde superior coincida con el del bloque.
Future<void> revealSection(BuildContext context) {
  return Scrollable.ensureVisible(
    context,
    duration: sectionRevealDuration,
    curve: Curves.easeOutCubic,
    alignmentPolicy: ScrollPositionAlignmentPolicy.keepVisibleAtStart,
  );
}
