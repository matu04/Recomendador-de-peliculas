import 'dart:typed_data';

/// Tamaño máximo de la foto de perfil (2 MiB); el backend aplica el mismo límite.
const maxAvatarBytes = 2 * 1024 * 1024;

enum AvatarProblem { tooLarge, unsupportedType }

/// Tipo real de la imagen según su contenido (firma del archivo), no según su
/// nombre ni su extensión. Devuelve null si no es JPEG ni PNG.
String? detectAvatarContentType(Uint8List b) {
  bool startsWith(List<int> sig, [int offset = 0]) {
    if (b.length < offset + sig.length) return false;
    for (var i = 0; i < sig.length; i++) {
      if (b[offset + i] != sig[i]) return false;
    }
    return true;
  }

  if (startsWith(const [0xFF, 0xD8, 0xFF])) return 'image/jpeg';
  if (startsWith(const [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])) {
    return 'image/png';
  }
  return null;
}

/// Validación previa a subir (el backend la repite: nunca confía en el cliente).
AvatarProblem? checkAvatar(Uint8List bytes) {
  if (bytes.length > maxAvatarBytes) return AvatarProblem.tooLarge;
  if (detectAvatarContentType(bytes) == null) {
    return AvatarProblem.unsupportedType;
  }
  return null;
}
