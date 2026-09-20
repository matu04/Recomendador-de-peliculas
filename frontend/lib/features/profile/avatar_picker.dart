import 'dart:typed_data';

import 'package:file_selector/file_selector.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'avatar_validation.dart';

/// Imagen elegida por el usuario. Solo importan sus bytes: el nombre del archivo
/// nunca se envía ni se usa como ruta.
class PickedImage {
  const PickedImage(this.bytes);

  final Uint8List bytes;
}

/// Abre el selector de archivos del sistema. Es una interfaz para poder
/// reemplazarla en los tests por un selector falso.
abstract class AvatarPicker {
  /// null si el usuario cancela. Lanza [AvatarPickTooLarge] si el archivo supera
  /// el máximo (se comprueba antes de leerlo entero).
  Future<PickedImage?> pick();
}

class AvatarPickTooLarge implements Exception {
  const AvatarPickTooLarge();
}

class FileSelectorAvatarPicker implements AvatarPicker {
  const FileSelectorAvatarPicker();

  static const _images = XTypeGroup(
    label: 'images',
    extensions: ['jpg', 'jpeg', 'png'],
    mimeTypes: ['image/jpeg', 'image/png'],
    uniformTypeIdentifiers: ['public.jpeg', 'public.png'],
  );

  @override
  Future<PickedImage?> pick() async {
    final file = await openFile(acceptedTypeGroups: const [_images]);
    if (file == null) return null;
    if (await file.length() > maxAvatarBytes) throw const AvatarPickTooLarge();
    return PickedImage(await file.readAsBytes());
  }
}

final avatarPickerProvider = Provider<AvatarPicker>(
  (ref) => const FileSelectorAvatarPicker(),
);
