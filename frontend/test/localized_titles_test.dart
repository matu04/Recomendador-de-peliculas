import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/features/movies/movies_repository.dart';
import 'package:movie_recommender/features/profile/profile_sections.dart';

import 'support/fake_api.dart';

/// Títulos oficiales por idioma. 155 solo tiene el inglés: en español TMDB
/// devuelve el título original, y la app nunca debe mostrar un texto vacío.
const _translations = {
  603: {'es': 'Matrix', 'en': 'The Matrix'},
  27205: {'es': 'Origen', 'en': 'Inception'},
  157336: {'es': 'Interestelar', 'en': 'Interstellar'},
  335984: {'es': 'Blade Runner 2049 (es)', 'en': 'Blade Runner 2049'},
  155: {'en': 'The Dark Knight'},
};

FakeApi _user({
  Iterable<Map<String, dynamic>> initialRequests = const [],
  Iterable<Map<String, dynamic>> initialWatched = const [],
  Iterable<Map<String, dynamic>> initialInterests = const [],
}) {
  final api = FakeApi(
    hasPreferences: true,
    // Guardadas con el título en inglés: el idioma no está fijado al guardar.
    favoriteIds: const [603, 27205, 155, 335984, 329865],
    initialRequests: initialRequests,
    initialWatched: initialWatched,
    initialInterests: initialInterests,
  );
  _translations.forEach((id, titles) => api.translations[id] = titles);
  return api;
}

Map<String, dynamic> _watched(int id, String savedTitle) => {
  'tmdb_movie_id': id,
  'title': savedTitle,
  'poster_path': null,
  'rating': 4,
  'created_at': '2026-01-01T00:00:00Z',
};

/// Un texto dentro de un widget con clave.
Finder _in(String key, String text) =>
    find.descendant(of: find.byKey(Key(key)), matching: find.text(text));

Future<void> _openTab(WidgetTester tester, String label) async {
  await tester.tap(find.text(label).first);
  await tester.pumpAndSettle();
}

/// Cambia el idioma desde los ajustes de Mi perfil, sin cerrar sesión.
Future<void> _switchLanguage(WidgetTester tester, String label) async {
  await tester.tap(find.byKey(const Key('profile_settings_button')));
  await tester.pumpAndSettle();
  await tester.tap(find.text(label));
  await tester.pumpAndSettle();
  await tester.tapAt(const Offset(5, 5)); // cierra la hoja de ajustes
  await tester.pumpAndSettle();
}

void main() {
  const desktop = Size(1280, 6000);

  group('Inicio y buscadores', () {
    testWidgets('destacadas, populares y búsqueda usan el título del idioma', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: desktop);

      // Cada película aparece en destacadas y en las populares del buscador.
      expect(_in('featured_movie_603', 'Matrix'), findsOneWidget);
      expect(_in('movie_tile_603', 'Matrix'), findsOneWidget);
      expect(_in('featured_movie_27205', 'Origen'), findsOneWidget);
      expect(_in('movie_tile_157336', 'Interestelar'), findsOneWidget);
      expect(find.text('The Matrix'), findsNothing);
      expect(api.languages.toSet(), {'es'});

      await tester.enterText(
        find.byKey(const Key('movie_search_field')),
        'inception',
      );
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(_in('movie_tile_27205', 'Origen'), findsOneWidget);
    });

    testWidgets('sin traducción se usa el título disponible, nunca vacío', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: desktop);

      // 155 no tiene título en español: TMDB devuelve el original.
      expect(_in('featured_movie_155', 'The Dark Knight'), findsOneWidget);
      expect(_in('movie_tile_155', 'The Dark Knight'), findsOneWidget);
    });

    testWidgets('en inglés se piden y muestran los títulos en inglés', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(
        tester,
        api,
        prefs: {'settings.locale': 'en'},
        loggedIn: true,
        size: desktop,
      );

      expect(_in('featured_movie_603', 'The Matrix'), findsOneWidget);
      expect(_in('featured_movie_27205', 'Inception'), findsOneWidget);
      expect(find.text('Matrix'), findsNothing);
      expect(api.languages.toSet(), {'en'});
      expect(_in('featured_section', 'Popular right now'), findsNothing);
      expect(_in('featured_section', 'Featured'), findsOneWidget);
    });
  });

  group('Mi perfil con películas guardadas antes', () {
    testWidgets(
      'favoritas, vistas, Me interesa e historial se muestran en el idioma',
      (tester) async {
        final api = _user(
          initialWatched: [_watched(157336, 'Interstellar')],
          initialInterests: [
            FakeApi.interest(27205, 'Inception', minute: 1),
            // Fuera del catálogo: la ficha no existe y queda el título guardado.
            FakeApi.interest(5555, 'Título guardado', minute: 2),
          ],
          initialRequests: [
            FakeApi.request(
              'req-1',
              'COMPLETED',
              recommendation: {
                ...FakeApi.recommendedMovie,
                'tmdb_movie_id': 603,
                'title': 'The Matrix',
              },
            ),
          ],
        );
        await pumpApp(tester, api, loggedIn: true, size: desktop);
        await _openTab(tester, 'Mi perfil');

        expect(_in('profile_favorite_603', 'Matrix'), findsOneWidget);
        expect(_in('profile_favorite_27205', 'Origen'), findsOneWidget);
        expect(_in('profile_watched_157336', 'Interestelar'), findsOneWidget);
        expect(_in('profile_interest_27205', 'Origen'), findsOneWidget);
        expect(_in('history_req-1', 'Matrix'), findsOneWidget);
        // Sin ficha disponible se conserva el título guardado (no queda vacío).
        expect(_in('profile_interest_5555', 'Título guardado'), findsOneWidget);
        expect(find.text('The Matrix'), findsNothing);

        // Los datos guardados no cambian: solo se muestran de otra forma.
        expect(api.watched.single['title'], 'Interstellar');
        expect(api.watched.single['rating'], 4);
        expect(api.interests.first['title'], 'Inception');
        expect(api.likes.any((l) => l['title'] == 'The Matrix'), isTrue);
      },
    );

    testWidgets('al cambiar de idioma los títulos se actualizan sin recargar', (
      tester,
    ) async {
      final api = _user(
        initialWatched: [_watched(157336, 'Interstellar')],
        initialInterests: [FakeApi.interest(27205, 'Inception', minute: 1)],
      );
      await pumpApp(tester, api, loggedIn: true, size: desktop);
      await _openTab(tester, 'Mi perfil');
      expect(_in('profile_watched_157336', 'Interestelar'), findsOneWidget);
      expect(_in('profile_favorite_603', 'Matrix'), findsOneWidget);

      await _switchLanguage(tester, 'English');

      expect(_in('profile_favorite_603', 'The Matrix'), findsOneWidget);
      expect(_in('profile_watched_157336', 'Interstellar'), findsOneWidget);
      expect(_in('profile_interest_27205', 'Inception'), findsOneWidget);
      expect(api.calls.where((c) => c.contains('/auth/login')), isEmpty);

      // Inicio también: destacadas y buscador se vuelven a pedir en inglés.
      await _openTab(tester, 'Home');
      expect(_in('featured_movie_603', 'The Matrix'), findsOneWidget);
      expect(_in('movie_tile_27205', 'Inception'), findsOneWidget);
      expect(api.languages.last, 'en');
    });
  });

  group('resultado de una recomendación', () {
    testWidgets('el título del resultado y de su ficha siguen el idioma', (
      tester,
    ) async {
      final api = _user()..pollScript = ['COMPLETED'];
      await pumpApp(tester, api, loggedIn: true, size: desktop);

      await tester.ensureVisible(
        find.byKey(const Key('request_recommendation_button')),
      );
      await tester.pump();
      await tester.tap(find.byKey(const Key('request_recommendation_button')));
      for (var i = 0; i < 5; i++) {
        await tester.pump(const Duration(milliseconds: 20));
      }
      await tester.pump(const Duration(seconds: 2));
      for (var i = 0; i < 5; i++) {
        await tester.pump(const Duration(milliseconds: 20));
      }
      await tester.pumpAndSettle();

      // El backend guardó "Blade Runner 2049"; en español se ve el oficial.
      expect(
        tester.widget<Text>(find.byKey(const Key('result_title'))).data,
        'Blade Runner 2049 (es)',
      );
      await tester.pumpWidget(const SizedBox.shrink());
    });
  });

  test('el proveedor de título por película usa (id, idioma) como clave', () {
    expect(movieTitleProvider((603, 'es')), movieTitleProvider((603, 'es')));
    expect(
      movieTitleProvider((603, 'es')) == movieTitleProvider((603, 'en')),
      isFalse,
    );
    expect(watchedPageSize, 5);
  });
}
