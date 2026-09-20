import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

const _fiveFavorites = [603, 27205, 155, 335984, 329865];

FakeApi completedUser({
  Iterable<int> favorites = _fiveFavorites,
  Iterable<Map<String, dynamic>> initialRequests = const [],
  Map<String, dynamic>? preferences,
}) => FakeApi(
  hasPreferences: true,
  favoriteIds: favorites,
  initialRequests: initialRequests,
  preferences:
      preferences ??
      {
        'favorite_genre_ids': [878],
        'avoided_genre_ids': [27],
        'taste_description': 'Me gustan los giros inesperados',
      },
);

Future<void> openProfile(WidgetTester tester) async {
  await tester.tap(find.text('Mi perfil').first);
  await tester.pumpAndSettle();
}

Finder _in(String key, String text) =>
    find.descendant(of: find.byKey(Key(key)), matching: find.text(text));

/// 25 populares falsas con ids 9001..9025 (más que el tope de Inicio).
final _manyPopular = [
  for (var i = 1; i <= 25; i++) (9000 + i, 'Popular $i', '2020-01-01'),
];

void main() {
  group('populares de Inicio', () {
    testWidgets('muestra como máximo 18 y no carga más al desplazarse', (
      tester,
    ) async {
      final api = completedUser()..popularCatalog = _manyPopular;
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 6000));

      expect(find.byKey(const Key('movie_tile_9018')), findsOneWidget);
      expect(find.byKey(const Key('movie_tile_9019')), findsNothing);
      expect(
        find.byWidgetPredicate(
          (w) => w.key.toString().startsWith("[<'movie_tile_"),
        ),
        findsNWidgets(18),
      );

      await tester.drag(find.byType(Scrollable).first, const Offset(0, -3000));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('movie_tile_9019')), findsNothing);
      expect(api.count('GET /api/v1/movies/popular'), lessThanOrEqualTo(2));
    });

    testWidgets('con menos de 18 muestra todas y la búsqueda no se limita', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 6000));
      expect(find.byKey(const Key('movie_tile_438631')), findsOneWidget);

      api.popularCatalog = _manyPopular;
      await tester.enterText(
        find.byKey(const Key('movie_search_field')),
        'popular',
      );
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      // La búsqueda no aplica el tope de populares: aparecen las 25.
      expect(api.count('GET /api/v1/movies/search'), 1);
      expect(find.byKey(const Key('movie_tile_9025')), findsOneWidget);
      expect(find.byKey(const Key('movie_tile_9019')), findsOneWidget);
    });
  });

  group('destacadas y ficha', () {
    testWidgets(
      'Inicio muestra cuatro destacadas sin subtítulo ni Groq y cada una abre su ficha',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);

        expect(find.byKey(const Key('featured_section')), findsOneWidget);
        expect(find.byKey(const Key('featured_movie_603')), findsOneWidget);
        expect(find.byKey(const Key('featured_movie_27205')), findsOneWidget);
        expect(find.byKey(const Key('featured_movie_157336')), findsOneWidget);
        expect(find.byKey(const Key('featured_movie_155')), findsOneWidget);
        expect(find.byKey(const Key('featured_movie_335984')), findsNothing);
        expect(_in('featured_section', 'Destacadas'), findsOneWidget);
        // El subtítulo de la sección ya no existe (el encabezado de la lista de
        // populares de abajo es otra sección y se conserva).
        expect(_in('featured_section', 'Populares ahora'), findsNothing);
        expect(api.calls, isNot(contains('POST /api/v1/recommendations')));
        // Destacadas y buscador de Inicio leen las populares una vez cada uno.
        expect(api.count('GET /api/v1/movies/popular'), 2);

        await tester.ensureVisible(
          find.byKey(const Key('featured_movie_157336')),
        );
        await tester.pump();
        await tester.tap(find.byKey(const Key('featured_movie_157336')));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('detail_title')), findsOneWidget);
        expect(find.text('Interstellar'), findsWidgets);
        expect(find.text('2014 · 2 h 16 min'), findsOneWidget);
        expect(find.text('Ciencia ficción'), findsOneWidget);
        expect(find.text('Sinopsis de Interstellar.'), findsOneWidget);
        expect(find.byKey(const Key('trailer_button')), findsOneWidget);
        // Es una ficha de catálogo: sin explicación personalizada.
        expect(find.byKey(const Key('detail_reasoning')), findsNothing);
        expect(api.calls, contains('GET /api/v1/movies/157336'));
      },
    );

    testWidgets('la ficha permite agregar y quitar la película de favoritas', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await tester.ensureVisible(
        find.byKey(const Key('featured_movie_157336')),
      );
      await tester.pump();
      await tester.tap(find.byKey(const Key('featured_movie_157336')));
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('detail_favorite_button')));
      await tester.pumpAndSettle();

      expect(api.bodies['PUT /api/v1/likes/157336'], {
        'title': 'Interstellar',
        'poster_path': '/p157336.jpg',
      });
      expect(find.text('Quitar de favoritas'), findsOneWidget);

      await tester.tap(find.byKey(const Key('detail_favorite_button')));
      await tester.pumpAndSettle();

      expect(api.calls, contains('DELETE /api/v1/likes/157336'));
      expect(find.text('Agregar a favoritas'), findsOneWidget);
    });

    testWidgets(
      'una película sin tráiler ofrece una alternativa (buscar en YouTube)',
      (tester) async {
        final api = completedUser(favorites: [603, 27205, 155, 335984, 264660]);
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        await tester.ensureVisible(
          find.byKey(const Key('profile_favorite_264660')),
        );
        await tester.pump();
        await tester.tap(find.byKey(const Key('profile_favorite_264660')));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('trailer_button')), findsNothing);
        expect(find.text('El tráiler no está disponible.'), findsOneWidget);
        expect(find.byKey(const Key('trailer_search_button')), findsOneWidget);
      },
    );

    testWidgets(
      'si la ficha no carga se mantiene el título y se puede reintentar',
      (tester) async {
        final api = completedUser()..failDetail = true;
        await pumpApp(tester, api, loggedIn: true);
        await tester.ensureVisible(find.byKey(const Key('featured_movie_603')));
        await tester.pump();
        await tester.tap(find.byKey(const Key('featured_movie_603')));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('detail_error')), findsOneWidget);
        expect(find.text('The Matrix'), findsWidgets);

        api.failDetail = false;
        await tester.tap(find.text('Reintentar'));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('detail_error')), findsNothing);
        expect(find.text('Sinopsis de The Matrix.'), findsOneWidget);
      },
    );

    testWidgets('si las destacadas no cargan se avisa y se puede reintentar', (
      tester,
    ) async {
      final api = completedUser()..failPopular = true;
      await pumpApp(tester, api, loggedIn: true);

      await tester.ensureVisible(find.byKey(const Key('featured_error')));
      expect(find.byKey(const Key('featured_error')), findsOneWidget);

      api.failPopular = false;
      await tester.tap(find.text('Reintentar'));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('featured_movie_603')), findsOneWidget);
    });
  });

  group('Mi perfil', () {
    testWidgets(
      'muestra al usuario, las preferencias, las favoritas y la sección de vistas reservada',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        expect(find.byKey(const Key('profile_username')), findsOneWidget);
        expect(find.text('5 favoritas'), findsOneWidget);
        // Preferencias con los nombres de los géneros (no los IDs).
        expect(find.text('Ciencia ficción'), findsOneWidget);
        expect(find.text('Terror'), findsOneWidget);
        expect(find.text('Me gustan los giros inesperados'), findsOneWidget);
        // Favoritas.
        expect(find.byKey(const Key('profile_favorite_603')), findsOneWidget);
        expect(
          find.byKey(const Key('profile_favorite_329865')),
          findsOneWidget,
        );
        // Vistas: sin ninguna, la sección lo indica.
        expect(find.byKey(const Key('profile_watched')), findsOneWidget);
        expect(find.byKey(const Key('no_watched')), findsOneWidget);
      },
    );

    testWidgets(
      'sin preferencias, favoritas ni historial se muestran estados vacíos',
      (tester) async {
        await pumpApp(tester, FakeApi(), loggedIn: true);
        await tester.tap(
          find.byKey(const Key('explore_button')),
          warnIfMissed: false,
        );
        await tester.pumpAndSettle();
        await openProfile(tester);

        expect(find.byKey(const Key('no_preferences')), findsOneWidget);
        expect(find.byKey(const Key('no_favorites')), findsOneWidget);
        expect(find.byKey(const Key('history_empty')), findsOneWidget);
      },
    );

    testWidgets(
      'el historial lista las recomendaciones y las completadas abren su ficha con la explicación',
      (tester) async {
        final api = completedUser(
          initialRequests: [
            FakeApi.request('req-2', 'FAILED'),
            FakeApi.request(
              'req-1',
              'COMPLETED',
              recommendation: FakeApi.recommendedMovie,
              createdAt: DateTime(2026, 9, 1, 10, 30),
            ),
          ],
        );
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        expect(find.byKey(const Key('history_req-2')), findsOneWidget);
        expect(find.byKey(const Key('status_pill_failed')), findsOneWidget);
        // Una recomendación completada no lleva etiqueta de estado.
        expect(find.byKey(const Key('status_pill_completed')), findsNothing);
        expect(
          find.descendant(
            of: find.byKey(const Key('history_req-1')),
            matching: find.text('Blade Runner 2049'),
          ),
          findsOneWidget,
        );

        await tester.ensureVisible(find.byKey(const Key('history_req-1')));
        await tester.pump();
        await tester.tap(find.byKey(const Key('history_req-1')));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('detail_reasoning')), findsOneWidget);
        expect(
          find.text(FakeApi.recommendedMovie['reasoning']! as String),
          findsOneWidget,
        );
      },
    );

    testWidgets('si el historial no carga se avisa y se puede reintentar', (
      tester,
    ) async {
      final api = completedUser()..failHistory = true;
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      expect(find.byKey(const Key('history_error')), findsOneWidget);

      api.failHistory = false;
      await tester.tap(find.text('Reintentar'));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('history_empty')), findsOneWidget);
    });

    testWidgets(
      'una recomendación completada aparece en el historial sin recargar',
      (tester) async {
        final api = completedUser()..pollScript = ['COMPLETED'];
        await pumpApp(tester, api, loggedIn: true);
        await tester.ensureVisible(
          find.byKey(const Key('request_recommendation_button')),
        );
        await tester.pump();
        await tester.tap(
          find.byKey(const Key('request_recommendation_button')),
        );
        for (var i = 0; i < 5; i++) {
          await tester.pump(const Duration(milliseconds: 20));
        }
        await tester.pump(const Duration(seconds: 2));
        for (var i = 0; i < 5; i++) {
          await tester.pump(const Duration(milliseconds: 20));
        }
        expect(find.byKey(const Key('recommendation_result')), findsOneWidget);

        await openProfile(tester);

        expect(find.byKey(const Key('history_req-1')), findsOneWidget);
        expect(
          find.descendant(
            of: find.byKey(const Key('history_req-1')),
            matching: find.text('Blade Runner 2049'),
          ),
          findsOneWidget,
        );
      },
    );

    testWidgets('quitar una favorita desde el perfil la borra en el backend', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      await tester.ensureVisible(find.byKey(const Key('remove_favorite_603')));
      await tester.pump();
      await tester.tap(find.byKey(const Key('remove_favorite_603')));
      await tester.pumpAndSettle();

      expect(api.calls, contains('DELETE /api/v1/likes/603'));
      expect(find.byKey(const Key('profile_favorite_603')), findsNothing);
      expect(find.text('4 favoritas'), findsOneWidget);
      expect(
        find.byKey(const Key('profile_header')),
        findsOneWidget,
        reason: 'no debe expulsar al usuario al onboarding',
      );
    });

    testWidgets(
      'editar preferencias: abre los gustos, guarda y vuelve al perfil',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        await tester.tap(find.byKey(const Key('edit_preferences_button')));
        await tester.pumpAndSettle();

        expect(find.text('Editar preferencias'), findsOneWidget);
        expect(find.byKey(const Key('explore_button')), findsNothing);
        expect(
          tester
              .widget<FilterChip>(find.byKey(const Key('favorite_genre_878')))
              .selected,
          isTrue,
        );

        await tester.tap(find.byKey(const Key('favorite_genre_35')));
        await tester.pumpAndSettle();
        await tester.ensureVisible(
          find.byKey(const Key('save_preferences_button')),
        );
        await tester.pump();
        await tester.tap(find.byKey(const Key('save_preferences_button')));
        await tester.pumpAndSettle();

        expect(
          (api.bodies['PUT /api/v1/me/preferences']!
              as Map)['favorite_genre_ids'],
          containsAll([878, 35]),
        );
        expect(find.byKey(const Key('profile_header')), findsOneWidget);
        expect(
          find.text('Comedia'),
          findsOneWidget,
          reason: 'el perfil debe mostrar lo recién guardado',
        );
      },
    );

    testWidgets(
      'el menú de ajustes muestra la cuenta, cambia el idioma y cierra sesión',
      (tester) async {
        await pumpApp(tester, completedUser(), loggedIn: true);
        await openProfile(tester);

        await tester.tap(find.byKey(const Key('profile_settings_button')));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('settings_username')), findsOneWidget);
        // La contraseña no se puede cambiar en esta versión: no hay aviso ni
        // placeholder de "próximamente".
        expect(find.text('Cambiar contraseña'), findsNothing);
        expect(find.text('Próximamente'), findsNothing);

        await tester.tap(find.text('English'));
        await tester.pumpAndSettle();
        expect(find.text('Sign out'), findsOneWidget);
        expect(find.text('Change password'), findsNothing);
        expect(find.text('Coming soon'), findsNothing);

        await tester.tap(find.byKey(const Key('logout_button')));
        await tester.pumpAndSettle();
        expect(find.byKey(const Key('submit_button')), findsOneWidget);
      },
    );

    testWidgets('en móvil el perfil no desborda', (tester) async {
      final api = completedUser(
        initialRequests: [
          FakeApi.request(
            'req-1',
            'COMPLETED',
            recommendation: FakeApi.recommendedMovie,
          ),
        ],
      );
      await pumpApp(tester, api, loggedIn: true, size: const Size(390, 900));
      await openProfile(tester);

      expect(tester.takeException(), isNull);
      expect(find.byType(NavigationBar), findsOneWidget);
    });
  });
}
