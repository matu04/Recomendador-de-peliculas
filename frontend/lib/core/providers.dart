import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';

import '../features/auth/auth_controller.dart';
import 'api/api_client.dart';

/// URL base de la API. Por defecto es relativa: en producción nginx sirve el
/// frontend y reenvía /api al backend desde el mismo origen (sin CORS). Se puede
/// cambiar con --dart-define=API_BASE_URL=... para pruebas locales.
const apiBaseUrl = String.fromEnvironment(
  'API_BASE_URL',
  defaultValue: '/api/v1',
);

/// Se inicializa en main() (y en los tests) con la instancia ya cargada.
final sharedPreferencesProvider = Provider<SharedPreferences>(
  (ref) =>
      throw UnimplementedError('sharedPreferencesProvider no fue inicializado'),
);

final httpClientProvider = Provider<http.Client>((ref) {
  final client = http.Client();
  ref.onDispose(client.close);
  return client;
});

final apiClientProvider = Provider<ApiClient>((ref) {
  return ApiClient(
    httpClient: ref.watch(httpClientProvider),
    baseUrl: apiBaseUrl,
    tokenProvider: () => ref.read(authControllerProvider)?.token,
    onUnauthorized: () => ref.read(authControllerProvider.notifier).logout(),
  );
});
