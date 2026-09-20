import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../auth/auth_controller.dart';
import '../me/me_controller.dart';
import 'avatar_repository.dart';

/// Bytes de la foto de perfil del usuario (null = avatar predeterminado). Se
/// descargan una vez con el token (una etiqueta de imagen no puede enviarlo) y se
/// conservan hasta que la foto cambia.
class AvatarController extends AsyncNotifier<Uint8List?> {
  @override
  Future<Uint8List?> build() async {
    if (ref.watch(authControllerProvider) == null) return null;
    // Solo depende de "hay foto o no": otros cambios del perfil no la recargan.
    final hasAvatar = ref.watch(
      meControllerProvider.select((me) => me.value?.hasAvatar ?? false),
    );
    if (!hasAvatar) return null;
    return ref.read(avatarRepositoryProvider).fetch();
  }

  /// Sube o reemplaza la foto. Si falla, el error llega a quien llamó y nada cambia.
  Future<void> upload(Uint8List bytes) async {
    await ref.read(avatarRepositoryProvider).upload(bytes);
    await _refreshAfterChange();
  }

  /// Elimina la foto y vuelve al avatar predeterminado.
  Future<void> remove() async {
    await ref.read(avatarRepositoryProvider).remove();
    await _refreshAfterChange();
  }

  Future<void> _refreshAfterChange() async {
    await ref.read(meControllerProvider.notifier).refresh();
    ref.invalidateSelf(); // recarga la foto; mientras tanto se conserva la anterior
  }
}

final avatarControllerProvider =
    AsyncNotifierProvider<AvatarController, Uint8List?>(AvatarController.new);
