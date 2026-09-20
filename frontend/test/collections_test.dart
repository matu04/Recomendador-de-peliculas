import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/core/widgets/pagination_bar.dart';
import 'package:movie_recommender/features/profile/profile_sections.dart';

import 'support/fake_api.dart';

const _fiveFavorites = [603, 27205, 155, 335984, 329865];

FakeApi completedUser({
  Iterable<int> favorites = _fiveFavorites,
  Iterable<Map<String, dynamic>> initialWatched = const [],
  Iterable<Map<String, dynamic>> initialInterests = const [],
  Iterable<Map<String, dynamic>> initialRequests = const [],
}) => FakeApi(
  hasPreferences: true,
  favoriteIds: favorites,
  initialWatched: initialWatched,
  initialInterests: initialInterests,
  initialRequests: initialRequests,
);

Future<void> openProfile(WidgetTester tester) async {
  await tester.tap(find.text('Mi perfil').first);
  await tester.pumpAndSettle();
}

Future<void> tapKey(WidgetTester tester, String key) async {
  await tester.ensureVisible(find.byKey(Key(key)));
  await tester.pump();
  await tester.tap(find.byKey(Key(key)));
  await tester.pumpAndSettle();
}

/// Abre la ficha de Interstellar (157336, no es favorita) desde Inicio.
Future<void> openInterstellar(WidgetTester tester) async {
  await tester.ensureVisible(find.byKey(const Key('featured_movie_157336')));
  await tester.pump();
  await tester.tap(find.byKey(const Key('featured_movie_157336')));
  await tester.pumpAndSettle();
}

/// Vistas con fecha creciente: la 1 es la más antigua y la n la más reciente.
List<Map<String, dynamic>> _watched(int n) => [
  for (var i = 1; i <= n; i++)
    {
      'tmdb_movie_id': 1000 + i,
      'title': 'Vista $i',
      'poster_path': null,
      'rating': null,
      'created_at': DateTime.utc(2026, 1, 1, 0, i).toIso8601String(),
    },
];

List<Map<String, dynamic>> _interests(int n) => [
  for (var i = 1; i <= n; i++)
    FakeApi.interest(2000 + i, 'Interés $i', minute: i),
];

bool _finishEnabled(WidgetTester tester) =>
    tester
        .widget<FilledButton>(find.byKey(const Key('finish_button')))
        .onPressed !=
    null;

void main() {
  group('onboarding: continuar siempre a la vista', () {
    testWidgets(
      'el botón está arriba, junto al progreso, y sigue ahí con resultados largos',
      (tester) async {
        final api = FakeApi(hasPreferences: true, favoriteIds: const [603]);
        await pumpApp(tester, api, size: const Size(390, 700));
        await login(tester);

        // Arriba: por encima del primer resultado y dentro del primer tercio.
        final button = tester.getTopLeft(
          find.byKey(const Key('finish_button')),
        );
        final firstResult = tester.getTopLeft(
          find.byKey(const Key('movie_tile_603')),
        );
        expect(button.dy, lessThan(firstResult.dy));
        expect(button.dy, lessThan(700 / 3));
        expect(_finishEnabled(tester), isFalse);

        // Desplazarse por los resultados no lo mueve (la barra es fija).
        await tester.drag(find.byType(ListView).first, const Offset(0, -600));
        await tester.pumpAndSettle();
        expect(
          tester.getTopLeft(find.byKey(const Key('finish_button'))).dy,
          button.dy,
        );

        // La barra es compacta: no ocupa una parte grande de una pantalla de móvil.
        expect(
          tester.getSize(find.byKey(const Key('favorites_bar'))).height,
          lessThan(700 * 0.4), // los tests usan una fuente de ancho exagerado
        );
      },
    );

    testWidgets('se habilita al reunir cinco y continúa a Inicio', (
      tester,
    ) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205, 155, 335984],
      );
      await pumpApp(tester, api);
      await login(tester);
      expect(_finishEnabled(tester), isFalse);

      await tester.tap(find.byKey(const Key('movie_tile_329865')));
      await tester.pumpAndSettle();
      expect(_finishEnabled(tester), isTrue);

      await tester.tap(find.byKey(const Key('finish_button')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('home_greeting')), findsOneWidget);
    });
  });

  group('favoritas: cinco es el mínimo, no el máximo', () {
    testWidgets('en el onboarding se puede seguir eligiendo tras la quinta', (
      tester,
    ) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205, 155, 335984],
      );
      await pumpApp(tester, api);
      await login(tester);
      expect(find.text('4 de 5 favoritas'), findsOneWidget);

      await tester.tap(find.byKey(const Key('movie_tile_329865')));
      await tester.pumpAndSettle();
      expect(_finishEnabled(tester), isTrue);

      // La sexta y la séptima: no hay tope.
      await tester.tap(find.byKey(const Key('movie_tile_264660')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('movie_tile_438631')));
      await tester.pumpAndSettle();

      expect(api.likes.length, 7);
      expect(find.text('7 favoritas'), findsOneWidget);
      expect(_finishEnabled(tester), isTrue);
    });

    testWidgets(
      'desde Mi perfil se agregan más favoritas sin volver al onboarding',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);
        expect(find.byKey(const Key('profile_favorite_603')), findsOneWidget);

        await tapKey(tester, 'add_favorites_button');
        expect(find.byKey(const Key('movie_search_field')), findsOneWidget);

        // Interstellar y Dune: la 6.ª y la 7.ª favorita. No hay tope.
        await tester.tap(find.byKey(const Key('movie_tile_157336')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const Key('movie_tile_438631')));
        await tester.pumpAndSettle();
        expect(api.likes.length, 7);
        expect(
          api.calls.where((c) => c.startsWith('PUT /api/v1/likes')).length,
          2,
        );

        await tester.tap(find.byKey(const Key('add_favorites_close')));
        await tester.pumpAndSettle();
        expect(
          find.byKey(const Key('profile_favorite_157336')),
          findsOneWidget,
        );
        expect(
          find.byKey(const Key('profile_favorite_438631')),
          findsOneWidget,
        );
        // Se sigue estando en Mi perfil: no se pasó por el onboarding.
        expect(find.byKey(const Key('profile_header')), findsOneWidget);
      },
    );

    testWidgets('desde la ficha también se agrega una sexta favorita', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);

      await tapKey(tester, 'detail_favorite_button');

      expect(api.likes.length, 6);
      expect(find.text('Quitar de favoritas'), findsOneWidget);
    });

    testWidgets('con muchas favoritas el carrusel no desborda en móvil', (
      tester,
    ) async {
      final api = completedUser(favorites: List.generate(30, (i) => 5000 + i));
      await pumpApp(tester, api, loggedIn: true, size: const Size(360, 800));
      await openProfile(tester);

      expect(tester.takeException(), isNull);
      final carousel = find.byKey(const Key('poster_carousel'));
      expect(carousel, findsOneWidget);
      // Los pósters conservan su ancho: no se comprimen para que quepan todos.
      final first = tester.getSize(
        find.byKey(const Key('profile_favorite_5000')),
      );
      expect(first.width, 132);
      // Desplazamiento natural con el dedo (el carrusel queda bajo la cabecera).
      await tester.ensureVisible(carousel);
      await tester.pumpAndSettle();
      await tester.drag(carousel, const Offset(-400, 0));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      final position = tester
          .state<ScrollableState>(
            find.descendant(of: carousel, matching: find.byType(Scrollable)),
          )
          .position;
      expect(position.pixels, greaterThan(300));
      // Sin flechas en móvil.
      expect(find.byKey(const Key('carousel_next')), findsNothing);
    });

    testWidgets('en escritorio hay flechas que desplazan el carrusel', (
      tester,
    ) async {
      final api = completedUser(favorites: List.generate(30, (i) => 5000 + i));
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 900));
      await openProfile(tester);

      expect(find.byKey(const Key('carousel_previous')), findsNothing);
      expect(find.byKey(const Key('carousel_next')), findsOneWidget);
      await tester.tap(find.byKey(const Key('carousel_next')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('carousel_previous')), findsOneWidget);
      expect(find.byKey(const Key('profile_favorite_5000')), findsNothing);
    });
  });

  group('paginación de vistas y de "Me interesa"', () {
    testWidgets('vistas: cinco por página, contador total y página activa', (
      tester,
    ) async {
      final api = completedUser(initialWatched: _watched(12));
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 3000));
      await openProfile(tester);

      // Más recientes primero: 12 a 8 en la página 1.
      for (final n in [12, 11, 10, 9, 8]) {
        expect(find.byKey(Key('profile_watched_${1000 + n}')), findsOneWidget);
      }
      expect(find.byKey(const Key('profile_watched_1007')), findsNothing);
      expect(watchedPageSize, 5);
      // El contador es el total de películas, no las de la página.
      expect(
        find.descendant(
          of: find.byKey(const Key('profile_watched')),
          matching: find.text('12'),
        ),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const Key('watched_pagination_page_3')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('profile_watched_1002')), findsOneWidget);
      expect(find.byKey(const Key('profile_watched_1001')), findsOneWidget);
      expect(find.byKey(const Key('profile_watched_1012')), findsNothing);
    });

    testWidgets('"Me interesa": cinco por página', (tester) async {
      final api = completedUser(initialInterests: _interests(9));
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 3000));
      await openProfile(tester);

      expect(interestsPageSize, 5);
      for (final n in [9, 8, 7, 6, 5]) {
        expect(find.byKey(Key('profile_interest_${2000 + n}')), findsOneWidget);
      }
      expect(find.byKey(const Key('profile_interest_2004')), findsNothing);
      expect(
        find.descendant(
          of: find.byKey(const Key('profile_interests')),
          matching: find.text('9'),
        ),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const Key('interests_pagination_next')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('profile_interest_2004')), findsOneWidget);
      expect(find.byKey(const Key('profile_interest_2001')), findsOneWidget);
      expect(find.byKey(const Key('profile_interest_2009')), findsNothing);
    });

    // Límites de la paginación de Vistas: (total, páginas, visibles en la 1).
    for (final (total, pages, onFirst) in [
      (0, 0, 0),
      (1, 1, 1),
      (5, 1, 5),
      (6, 2, 5),
      (10, 2, 5),
      (11, 3, 5),
    ]) {
      testWidgets('vistas con $total películas: $pages páginas', (
        tester,
      ) async {
        final api = completedUser(initialWatched: _watched(total));
        await pumpApp(
          tester,
          api,
          loggedIn: true,
          size: const Size(1280, 3000),
        );
        await openProfile(tester);

        expect(pageCount(total, watchedPageSize), pages);
        final visible = [
          for (var n = 1; n <= total; n++)
            if (find
                .byKey(Key('profile_watched_${1000 + n}'))
                .evaluate()
                .isNotEmpty)
              n,
        ];
        expect(visible.length, onFirst);
        // La página 1 muestra las más recientes.
        expect(
          visible,
          [for (var n = total; n > total - onFirst; n--) n].reversed.toList(),
        );
        // La barra solo aparece si hay más de una página.
        expect(
          find.byKey(const Key('watched_pagination_next')),
          pages > 1 ? findsOneWidget : findsNothing,
        );
        if (pages > 1) {
          await tester.tap(find.byKey(Key('watched_pagination_page_$pages')));
          await tester.pumpAndSettle();
          // La última página tiene el resto y arranca en la más antigua.
          final rest = total - (pages - 1) * watchedPageSize;
          expect(find.byKey(const Key('profile_watched_1001')), findsOneWidget);
          expect(
            find.byKey(Key('profile_watched_${1000 + total}')),
            findsNothing,
          );
          expect(rest, greaterThan(0));
        }
      });
    }

    testWidgets('cada paginación es independiente de la otra', (tester) async {
      final api = completedUser(
        initialWatched: _watched(12),
        initialInterests: _interests(15),
      );
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 3000));
      await openProfile(tester);

      await tester.tap(find.byKey(const Key('watched_pagination_page_2')));
      await tester.pumpAndSettle();

      // Vistas en la página 2; "Me interesa" sigue en la 1.
      expect(find.byKey(const Key('profile_watched_1007')), findsOneWidget);
      expect(find.byKey(const Key('profile_interest_2015')), findsOneWidget);

      await tester.tap(find.byKey(const Key('interests_pagination_page_3')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('profile_interest_2001')), findsOneWidget);
      // Y las vistas no se movieron.
      expect(find.byKey(const Key('profile_watched_1007')), findsOneWidget);
    });

    testWidgets('puntuar no cambia el orden ni mueve elementos de página', (
      tester,
    ) async {
      final api = completedUser(initialWatched: _watched(7));
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 3000));
      await openProfile(tester);

      // La más antigua (1001) está en la página 2; la más reciente (1007), en la 1.
      expect(find.byKey(const Key('profile_watched_1007')), findsOneWidget);
      expect(find.byKey(const Key('profile_watched_1001')), findsNothing);

      await tapKey(tester, 'watched_1003_star_4'); // puntuar en la página 1
      expect(
        api.watched.firstWhere((w) => w['tmdb_movie_id'] == 1003)['rating'],
        4,
      );

      // Sigue todo donde estaba (el backend/lista mueve lo puntuado al inicio, pero
      // el orden por fecha de alta lo compensa).
      expect(find.byKey(const Key('profile_watched_1003')), findsOneWidget);
      expect(find.byKey(const Key('profile_watched_1007')), findsOneWidget);
      expect(find.byKey(const Key('profile_watched_1001')), findsNothing);
    });

    testWidgets(
      'quitar el último de la última página vuelve a una página válida',
      (tester) async {
        final api = completedUser(initialInterests: _interests(6));
        await pumpApp(
          tester,
          api,
          loggedIn: true,
          size: const Size(1280, 3000),
        );
        await openProfile(tester);
        await tester.tap(find.byKey(const Key('interests_pagination_page_2')));
        await tester.pumpAndSettle();
        expect(find.byKey(const Key('profile_interest_2001')), findsOneWidget);

        await tapKey(tester, 'remove_interest_2001');

        // Quedan 5: una sola página, con sus 5 elementos y sin paginador.
        expect(find.byKey(const Key('profile_interest_2006')), findsOneWidget);
        expect(
          find.byKey(const Key('interests_pagination_next')),
          findsNothing,
        );
      },
    );
  });

  group('paginación del historial', () {
    testWidgets('8 por página, la más reciente primero', (tester) async {
      // 10 solicitudes: req-10 es la más reciente.
      final api = completedUser(
        initialRequests: [
          for (var n = 10; n >= 1; n--)
            FakeApi.request(
              'req-$n',
              'COMPLETED',
              recommendation: FakeApi.recommendedMovie,
              createdAt: DateTime.utc(2026, 1, n),
            ),
        ],
      );
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 6000));
      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();

      expect(historyPageSize, 8);
      for (final n in [10, 9, 8, 7, 6, 5, 4, 3]) {
        expect(find.byKey(Key('history_req-$n')), findsOneWidget);
      }
      expect(find.byKey(const Key('history_req-2')), findsNothing);

      await tester.tap(find.byKey(const Key('history_pagination_page_2')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('history_req-2')), findsOneWidget);
      expect(find.byKey(const Key('history_req-1')), findsOneWidget);
      expect(find.byKey(const Key('history_req-10')), findsNothing);
    });
  });

  group('"Me interesa" desde la ficha', () {
    testWidgets('se marca, se refleja en el perfil y se desmarca', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);

      expect(find.text('Me interesa'), findsOneWidget);
      await tapKey(tester, 'detail_interest_button');

      expect(api.bodies['PUT /api/v1/interests/157336'], {
        'title': 'Interstellar',
        'poster_path': '/p157336.jpg',
      });
      expect(find.text('Quitar de Me interesa'), findsOneWidget);
      // Es una categoría propia: no toca favoritas ni vistas.
      expect(api.likes.any((l) => l['tmdb_movie_id'] == 157336), isFalse);
      expect(api.watched.any((w) => w['tmdb_movie_id'] == 157336), isFalse);
      expect(find.text('Quitar de favoritas'), findsNothing);
      expect(find.text('Quitar de vistas'), findsNothing);

      // Al volver a abrir la ficha el estado es el correcto.
      await tester.tap(find.byKey(const Key('detail_close_button')));
      await tester.pumpAndSettle();
      await openInterstellar(tester);
      expect(find.text('Quitar de Me interesa'), findsOneWidget);
      await tester.tap(find.byKey(const Key('detail_close_button')));
      await tester.pumpAndSettle();

      // Se ve en Mi perfil.
      await openProfile(tester);
      expect(find.byKey(const Key('profile_interest_157336')), findsOneWidget);

      // Y se desmarca desde la ficha (abierta desde Mi perfil).
      await tester.tap(find.byKey(const Key('profile_interest_157336')));
      await tester.pumpAndSettle();
      await tapKey(tester, 'detail_interest_button');
      expect(api.calls, contains('DELETE /api/v1/interests/157336'));
      await tester.tap(find.byKey(const Key('detail_close_button')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('profile_interest_157336')), findsNothing);
      expect(find.byKey(const Key('no_interests')), findsOneWidget);
    });

    testWidgets(
      'una película puede ser favorita, vista y de interés a la vez',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openInterstellar(tester);

        await tapKey(tester, 'detail_favorite_button');
        await tapKey(tester, 'detail_watched_button');
        await tapKey(tester, 'detail_interest_button');

        expect(find.text('Quitar de favoritas'), findsOneWidget);
        expect(find.text('Quitar de vistas'), findsOneWidget);
        expect(find.text('Quitar de Me interesa'), findsOneWidget);

        // Quitar el interés no quita las otras dos.
        await tapKey(tester, 'detail_interest_button');
        expect(find.text('Quitar de favoritas'), findsOneWidget);
        expect(find.text('Quitar de vistas'), findsOneWidget);
        expect(find.text('Me interesa'), findsOneWidget);
      },
    );

    testWidgets('si falla al guardar avisa y no cambia el estado', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);
      api.failInterests = true;

      await tapKey(tester, 'detail_interest_button');

      expect(
        find.text('No se pudo guardar el cambio. Inténtalo de nuevo.'),
        findsOneWidget,
      );
      expect(find.text('Me interesa'), findsOneWidget);
    });

    testWidgets(
      'el "Me interesa" de una recomendación aparece en la colección',
      (tester) async {
        final api = completedUser(
          initialRequests: [
            FakeApi.request(
              'req-1',
              'COMPLETED',
              recommendation: FakeApi.recommendedMovie,
            ),
          ],
        );
        await pumpApp(
          tester,
          api,
          loggedIn: true,
          size: const Size(1280, 3000),
        );
        await openProfile(tester);
        expect(find.byKey(const Key('no_interests')), findsOneWidget);

        await tapKey(tester, 'history_req-1_feedback_interested');

        expect(api.interests.length, 1);
        final id = FakeApi.recommendedMovie['tmdb_movie_id'];
        expect(find.byKey(Key('profile_interest_$id')), findsOneWidget);

        // Retirar el feedback lo saca de la colección.
        await tapKey(tester, 'history_req-1_feedback_interested');
        expect(find.byKey(Key('profile_interest_$id')), findsNothing);
      },
    );
  });

  group('la recomendación completada no lleva etiqueta de estado', () {
    testWidgets('el historial no muestra "Completada" pero sí "Fallida"', (
      tester,
    ) async {
      final api = completedUser(
        initialRequests: [
          FakeApi.request('req-2', 'FAILED'),
          FakeApi.request(
            'req-1',
            'COMPLETED',
            recommendation: FakeApi.recommendedMovie,
          ),
        ],
      );
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 3000));
      await openProfile(tester);

      expect(find.text('Completada'), findsNothing);
      expect(find.byKey(const Key('status_pill_failed')), findsOneWidget);
    });
  });
}
