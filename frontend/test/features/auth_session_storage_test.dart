import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/features/auth/session.dart';
import 'package:movie_recommender/features/auth/session_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

Future<SessionStorage> _storage() async {
  SharedPreferences.setMockInitialValues({});
  return SessionStorage(await SharedPreferences.getInstance());
}

void main() {
  test('guarda y recupera una sesión vigente', () async {
    final storage = await _storage();
    final expiresAt = DateTime.now().add(const Duration(minutes: 30));

    await storage.save(
      Session(token: 't', expiresAt: expiresAt, username: 'mateo'),
    );
    final loaded = storage.load();

    expect(loaded?.token, 't');
    expect(loaded?.username, 'mateo');
    expect(loaded?.expiresAt.isAtSameMomentAs(expiresAt), isTrue);
  });

  test('una sesión vencida no se recupera y se borra', () async {
    final storage = await _storage();
    await storage.save(
      Session(
        token: 't',
        expiresAt: DateTime.now().subtract(const Duration(minutes: 1)),
        username: 'mateo',
      ),
    );

    expect(storage.load(), isNull);
    expect(storage.load(), isNull);
  });

  test('clear elimina la sesión', () async {
    final storage = await _storage();
    await storage.save(
      Session(
        token: 't',
        expiresAt: DateTime.now().add(const Duration(minutes: 30)),
        username: 'mateo',
      ),
    );

    await storage.clear();

    expect(storage.load(), isNull);
  });
}
