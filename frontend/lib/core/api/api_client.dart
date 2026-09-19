import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

/// Error de una llamada a la API.
///
/// [statusCode] es null cuando no hubo respuesta (red caída, timeout). El
/// [serverMessage] viene en español desde el backend y solo sirve para
/// diagnóstico: la interfaz traduce según el status, no lo muestra.
class ApiException implements Exception {
  const ApiException({this.statusCode, this.serverMessage, this.code});

  /// Respuesta 2xx con un cuerpo que no cumple el contrato esperado.
  const ApiException.invalidResponse()
    : statusCode = 0,
      serverMessage = 'respuesta inesperada',
      code = null;

  final int? statusCode;
  final String? serverMessage;

  /// Código estable que el backend agrega a algunos errores (por ejemplo
  /// not_enough_favorites) para que la interfaz no dependa del texto.
  final String? code;

  bool get isNetworkError => statusCode == null;

  @override
  String toString() => 'ApiException($statusCode, $serverMessage)';
}

/// Cliente mínimo de la API JSON del backend. Agrega el JWT cuando hay sesión
/// y avisa con [onUnauthorized] si el backend rechaza un token que sí se envió
/// (sesión vencida); un 401 sin token, como un login fallido, no lo dispara.
class ApiClient {
  ApiClient({
    required http.Client httpClient,
    required this.baseUrl,
    this.tokenProvider,
    this.onUnauthorized,
    this.timeout = const Duration(seconds: 15),
  }) : _http = httpClient;

  final http.Client _http;
  final String baseUrl;
  final String? Function()? tokenProvider;
  final void Function()? onUnauthorized;
  final Duration timeout;

  Future<Map<String, dynamic>> get(String path) => _send('GET', path);

  Future<Map<String, dynamic>> post(
    String path, {
    Map<String, dynamic>? body,
  }) => _send('POST', path, body: body);

  Future<Map<String, dynamic>> put(String path, {Map<String, dynamic>? body}) =>
      _send('PUT', path, body: body);

  Future<void> delete(String path) => _send('DELETE', path);

  Future<Map<String, dynamic>> _send(
    String method,
    String path, {
    Map<String, dynamic>? body,
  }) async {
    final request = http.Request(method, Uri.parse('$baseUrl$path'))
      ..headers['Accept'] = 'application/json';
    final token = tokenProvider?.call();
    if (token != null) {
      request.headers['Authorization'] = 'Bearer $token';
    }
    if (body != null) {
      request.headers['Content-Type'] = 'application/json';
      request.body = jsonEncode(body);
    }

    final http.Response response;
    try {
      final streamed = await _http.send(request).timeout(timeout);
      response = await http.Response.fromStream(streamed);
    } on TimeoutException {
      throw const ApiException();
    } on http.ClientException {
      throw const ApiException();
    }

    final decoded = _decodeObject(response);
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return decoded ?? const {};
    }
    if (response.statusCode == 401 && token != null) {
      onUnauthorized?.call();
    }
    throw ApiException(
      statusCode: response.statusCode,
      serverMessage: decoded?['error'] as String?,
      code: decoded?['code'] as String?,
    );
  }

  Map<String, dynamic>? _decodeObject(http.Response response) {
    if (response.bodyBytes.isEmpty) return null;
    try {
      final decoded = jsonDecode(utf8.decode(response.bodyBytes));
      return decoded is Map<String, dynamic> ? decoded : null;
    } on FormatException {
      return null;
    }
  }
}
