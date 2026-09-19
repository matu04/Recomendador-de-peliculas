import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'auth_repository.dart';
import 'session.dart';
import 'session_storage.dart';

/// Estado de la sesión: null = sin sesión. Los errores de login y registro no
/// pasan al estado: se propagan como ApiException a quien llamó, para que el
/// formulario los muestre sin que el router reaccione.
class AuthController extends Notifier<Session?> {
  @override
  Session? build() => ref.read(sessionStorageProvider).load();

  Future<void> login(String username, String password) async {
    final session = await ref
        .read(authRepositoryProvider)
        .login(username, password);
    await ref.read(sessionStorageProvider).save(session);
    state = session;
  }

  Future<void> register(String username, String password) async {
    await ref.read(authRepositoryProvider).register(username, password);
    await login(username, password);
  }

  Future<void> logout() async {
    await ref.read(sessionStorageProvider).clear();
    state = null;
  }
}

final authControllerProvider = NotifierProvider<AuthController, Session?>(
  AuthController.new,
);
