import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../core/providers.dart';
import 'session.dart';

/// Persiste la sesión para que sobreviva a recargar la página.
///
/// LIMITACIÓN DE SEGURIDAD: en Web, shared_preferences usa localStorage, que
/// cualquier script ejecutado en este origen puede leer (por ejemplo ante una
/// vulnerabilidad XSS). No es un almacenamiento seguro frente a scripts
/// maliciosos. Se acepta en esta versión porque el JWT vence a los 60 minutos y
/// no hay refresh tokens; una cookie HttpOnly exigiría cambiar el backend.
class SessionStorage {
  SessionStorage(this._prefs);

  static const _tokenKey = 'session.token';
  static const _expiresAtKey = 'session.expires_at';
  static const _usernameKey = 'session.username';

  final SharedPreferences _prefs;

  /// Devuelve la sesión guardada, o null si no hay o ya venció (en ese caso
  /// la borra).
  Session? load() {
    final token = _prefs.getString(_tokenKey);
    final expiresAt = DateTime.tryParse(_prefs.getString(_expiresAtKey) ?? '');
    final username = _prefs.getString(_usernameKey);
    if (token == null || expiresAt == null || username == null) return null;

    final session = Session(
      token: token,
      expiresAt: expiresAt,
      username: username,
    );
    if (session.isExpired) {
      clear();
      return null;
    }
    return session;
  }

  Future<void> save(Session session) async {
    await _prefs.setString(_tokenKey, session.token);
    await _prefs.setString(_expiresAtKey, session.expiresAt.toIso8601String());
    await _prefs.setString(_usernameKey, session.username);
  }

  Future<void> clear() async {
    await _prefs.remove(_tokenKey);
    await _prefs.remove(_expiresAtKey);
    await _prefs.remove(_usernameKey);
  }
}

final sessionStorageProvider = Provider<SessionStorage>(
  (ref) => SessionStorage(ref.watch(sharedPreferencesProvider)),
);
