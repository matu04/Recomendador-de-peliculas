import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'me.dart';

class MeRepository {
  MeRepository(this._api);

  final ApiClient _api;

  Future<Me> fetch() async {
    try {
      return Me.fromJson(await _api.get('/me'));
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  /// Guarda el nombre visible; un texto vacío lo quita (se vuelve a mostrar el
  /// usuario).
  Future<void> updateDisplayName(String displayName) => _api.put(
    '/me/profile',
    body: {'display_name': displayName.trim().isEmpty ? null : displayName},
  );
}

final meRepositoryProvider = Provider<MeRepository>(
  (ref) => MeRepository(ref.watch(apiClientProvider)),
);
