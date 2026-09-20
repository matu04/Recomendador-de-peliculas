import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/features/profile/avatar_validation.dart';
import 'package:movie_recommender/features/profile/display_name_validation.dart';

Uint8List bytes(List<int> b) => Uint8List.fromList(b);

void main() {
  group('tipo real de la foto', () {
    test('reconoce JPEG y PNG por su contenido', () {
      expect(
        detectAvatarContentType(bytes([0xFF, 0xD8, 0xFF, 0xE0, 1, 2])),
        'image/jpeg',
      );
      expect(
        detectAvatarContentType(
          bytes([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0]),
        ),
        'image/png',
      );
    });

    test('rechaza lo que no es una imagen admitida, sin importar el nombre', () {
      expect(detectAvatarContentType(bytes('hola'.codeUnits)), isNull);
      expect(detectAvatarContentType(bytes('<html>'.codeUnits)), isNull);
      expect(detectAvatarContentType(bytes('GIF89a....'.codeUnits)), isNull);
      expect(detectAvatarContentType(bytes([])), isNull);
      expect(detectAvatarContentType(bytes([0xFF, 0xD8])), isNull); // truncado
      // WebP ya no se admite (solo JPEG y PNG); tampoco otros RIFF como un WAV.
      expect(
        detectAvatarContentType(
          bytes([...'RIFF'.codeUnits, 1, 0, 0, 0, ...'WEBPVP8 '.codeUnits]),
        ),
        isNull,
      );
      expect(
        detectAvatarContentType(
          bytes([...'RIFF'.codeUnits, 1, 0, 0, 0, ...'WAVEfmt '.codeUnits]),
        ),
        isNull,
      );
    });

    test('checkAvatar valida tipo y tamaño (2 MiB inclusive)', () {
      final png = [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A];
      Uint8List sized(int n) =>
          bytes([...png, ...List.filled(n - png.length, 0)]);
      expect(checkAvatar(sized(maxAvatarBytes)), isNull);
      expect(checkAvatar(sized(maxAvatarBytes + 1)), AvatarProblem.tooLarge);
      expect(
        checkAvatar(bytes('texto'.codeUnits)),
        AvatarProblem.unsupportedType,
      );
    });
  });

  group('nombre visible', () {
    test('vacío o solo espacios es válido (se usa el usuario)', () {
      expect(checkDisplayName(''), isNull);
      expect(checkDisplayName('    '), isNull);
    });

    test('normaliza espacios como el backend', () {
      expect(normalizeDisplayName('  Mateo   Sepich '), 'Mateo Sepich');
      expect(normalizeDisplayName('   '), '');
    });

    test('límite de 40 caracteres, contando emoji como uno', () {
      expect(checkDisplayName('a' * 40), isNull);
      expect(checkDisplayName('a' * 41), DisplayNameProblem.tooLong);
      expect(checkDisplayName('🎬' * 40), isNull);
      expect(checkDisplayName('🎬' * 41), DisplayNameProblem.tooLong);
      // Los espacios sobrantes no cuentan.
      expect(checkDisplayName('  ${'a' * 40}  '), isNull);
    });

    test('rechaza saltos de línea, tabulaciones y caracteres invisibles', () {
      for (final bad in ['a\nb', 'a\tb', 'a\u0000b', 'a\u200bb', 'a\u202eb']) {
        expect(
          checkDisplayName(bad),
          DisplayNameProblem.invalidCharacters,
          reason: bad.codeUnits.toString(),
        );
      }
      expect(checkDisplayName('Ñandú Café 🎬'), isNull);
    });
  });
}
