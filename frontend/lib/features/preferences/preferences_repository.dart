import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'preferences.dart';

class PreferencesRepository {
  PreferencesRepository(this._api);

  final ApiClient _api;

  Future<Preferences> fetch() async {
    try {
      return Preferences.fromJson(await _api.get('/me/preferences'));
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }

  Future<Preferences> save(Preferences preferences) async {
    try {
      return Preferences.fromJson(
        await _api.put('/me/preferences', body: preferences.toJson()),
      );
    } on TypeError {
      throw const ApiException.invalidResponse();
    }
  }
}

final preferencesRepositoryProvider = Provider<PreferencesRepository>(
  (ref) => PreferencesRepository(ref.watch(apiClientProvider)),
);

/// Preferencias guardadas (para mostrarlas en Mi perfil). Se invalida al guardar.
final preferencesProvider = FutureProvider.autoDispose<Preferences>(
  (ref) => ref.watch(preferencesRepositoryProvider).fetch(),
);
