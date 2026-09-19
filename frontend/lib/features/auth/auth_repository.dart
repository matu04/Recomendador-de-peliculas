import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'session.dart';

class AuthRepository {
  AuthRepository(this._api);

  final ApiClient _api;

  Future<void> register(String username, String password) async {
    await _api.post(
      '/auth/register',
      body: {'username': username, 'password': password},
    );
  }

  Future<Session> login(String username, String password) async {
    final json = await _api.post(
      '/auth/login',
      body: {'username': username, 'password': password},
    );
    final token = json['token'];
    final expiresAt = DateTime.tryParse(json['expires_at'] as String? ?? '');
    if (token is! String || expiresAt == null) {
      throw const ApiException.invalidResponse();
    }
    return Session(token: token, expiresAt: expiresAt, username: username);
  }
}

final authRepositoryProvider = Provider<AuthRepository>(
  (ref) => AuthRepository(ref.watch(apiClientProvider)),
);
