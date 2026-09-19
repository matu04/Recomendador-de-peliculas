import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:movie_recommender/core/api/api_client.dart';

http.Response _json(int status, Object body) => http.Response(
  jsonEncode(body),
  status,
  headers: {'content-type': 'application/json; charset=utf-8'},
);

ApiClient _client(
  MockClientHandler handler, {
  String? token,
  void Function()? onUnauthorized,
}) {
  return ApiClient(
    httpClient: MockClient(handler),
    baseUrl: 'http://api.test/api/v1',
    tokenProvider: () => token,
    onUnauthorized: onUnauthorized,
  );
}

void main() {
  test('envía el JWT en Authorization cuando hay sesión', () async {
    String? authorization;
    final client = _client((request) async {
      authorization = request.headers['Authorization'];
      return _json(200, {'likes': []});
    }, token: 'abc');

    await client.get('/likes');

    expect(authorization, 'Bearer abc');
  });

  test(
    'no envía Authorization sin sesión y serializa el body como JSON',
    () async {
      Map<String, String>? headers;
      Object? body;
      final client = _client((request) async {
        headers = request.headers;
        body = jsonDecode(request.body);
        return _json(200, {'token': 't'});
      });

      await client.post(
        '/auth/login',
        body: {'username': 'u', 'password': 'p'},
      );

      expect(headers!.containsKey('Authorization'), isFalse);
      expect(body, {'username': 'u', 'password': 'p'});
    },
  );

  test('un 401 con token avisa a onUnauthorized', () async {
    var calls = 0;
    final client = _client(
      (request) async => _json(401, {'error': 'token inválido'}),
      token: 'vencido',
      onUnauthorized: () => calls++,
    );

    await expectLater(
      client.get('/likes'),
      throwsA(
        isA<ApiException>().having((e) => e.statusCode, 'statusCode', 401),
      ),
    );
    expect(calls, 1);
  });

  test('un 401 sin token (login fallido) no cierra ninguna sesión', () async {
    var calls = 0;
    final client = _client(
      (request) async => _json(401, {'error': 'credenciales inválidas'}),
      onUnauthorized: () => calls++,
    );

    await expectLater(
      client.post('/auth/login', body: {}),
      throwsA(isA<ApiException>()),
    );
    expect(calls, 0);
  });

  test('un error HTTP conserva status y mensaje del servidor', () async {
    final client = _client(
      (request) async => _json(409, {'error': 'username ya registrado'}),
    );

    await expectLater(
      client.post('/auth/register', body: {}),
      throwsA(
        isA<ApiException>()
            .having((e) => e.statusCode, 'statusCode', 409)
            .having(
              (e) => e.serverMessage,
              'serverMessage',
              'username ya registrado',
            ),
      ),
    );
  });

  test('un fallo de red se distingue de una respuesta HTTP', () async {
    final client = _client(
      (request) async => throw http.ClientException('sin red'),
    );

    await expectLater(
      client.get('/likes'),
      throwsA(
        isA<ApiException>().having(
          (e) => e.isNetworkError,
          'isNetworkError',
          isTrue,
        ),
      ),
    );
  });

  test(
    'un cuerpo que no es JSON en una respuesta exitosa devuelve un mapa vacío',
    () async {
      final client = _client(
        (request) async => http.Response('no es json', 200),
      );

      expect(await client.get('/likes'), isEmpty);
    },
  );

  test(
    'PUT y DELETE usan el método correcto y un 204 sin cuerpo no es un error',
    () async {
      final seen = <String>[];
      final client = _client((request) async {
        seen.add('${request.method} ${request.url.path}');
        return request.method == 'DELETE'
            ? http.Response('', 204)
            : _json(200, {'ok': true});
      }, token: 'abc');

      await client.put('/me/preferences', body: {'taste_description': 'x'});
      await client.delete('/likes/603');

      expect(seen, ['PUT /api/v1/me/preferences', 'DELETE /api/v1/likes/603']);
    },
  );

  test('un error conserva el code estable del backend', () async {
    final client = _client(
      (request) async => _json(422, {
        'error': 'se necesitan al menos 5 películas favoritas',
        'code': 'not_enough_favorites',
      }),
    );

    await expectLater(
      client.post('/recommendations'),
      throwsA(
        isA<ApiException>()
            .having((e) => e.statusCode, 'statusCode', 422)
            .having((e) => e.code, 'code', 'not_enough_favorites'),
      ),
    );
  });
}
