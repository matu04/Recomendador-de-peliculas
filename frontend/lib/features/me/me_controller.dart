import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../auth/auth_controller.dart';
import 'me.dart';
import 'me_repository.dart';

/// Estado propio del usuario (null = sin sesión). Se recarga al iniciar sesión y
/// cada vez que cambian sus favoritas o preferencias, sin pasar por "cargando":
/// así la pantalla actual no se reemplaza mientras se actualiza el contador.
class MeController extends AsyncNotifier<Me?> {
  @override
  Future<Me?> build() async {
    if (ref.watch(authControllerProvider) == null) return null;
    return ref.read(meRepositoryProvider).fetch();
  }

  /// Guarda el nombre visible y refleja el resultado en toda la app.
  Future<void> updateDisplayName(String displayName) async {
    await ref.read(meRepositoryProvider).updateDisplayName(displayName);
    await refresh();
  }

  Future<void> refresh() async {
    final me = await ref.read(meRepositoryProvider).fetch();
    state = AsyncData(me);
  }
}

final meControllerProvider = AsyncNotifierProvider<MeController, Me?>(
  MeController.new,
);

/// El usuario eligió explorar la app sin completar el onboarding. Vive solo en
/// memoria: al volver a abrir la app, el onboarding se ofrece de nuevo.
class OnboardingSkipController extends Notifier<bool> {
  @override
  bool build() {
    ref.watch(authControllerProvider); // se reinicia con cada sesión
    return false;
  }

  void skip() => state = true;
}

final onboardingSkippedProvider =
    NotifierProvider<OnboardingSkipController, bool>(
      OnboardingSkipController.new,
    );
