import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

const _fiveFavorites = [603, 27205, 155, 335984, 329865];

FakeApi completedUser({
  Iterable<Map<String, dynamic>> initialRequests = const [],
  Iterable<Map<String, dynamic>> initialWatched = const [],
}) => FakeApi(
  hasPreferences: true,
  favoriteIds: _fiveFavorites,
  initialRequests: initialRequests,
  initialWatched: initialWatched,
);

Map<String, dynamic> watchedItem(int id, String title, {int? rating}) => {
  'tmdb_movie_id': id,
  'title': title,
  'poster_path': null,
  'rating': rating,
};

Future<void> openProfile(WidgetTester tester) async {
  await tester.tap(find.text('Mi perfil').first);
  await tester.pumpAndSettle();
}

/// Abre la ficha de Interstellar (157336, que no es favorita) desde Inicio.
Future<void> openInterstellar(WidgetTester tester) async {
  await tester.ensureVisible(find.byKey(const Key('featured_movie_157336')));
  await tester.pump();
  await tester.tap(find.byKey(const Key('featured_movie_157336')));
  await tester.pumpAndSettle();
}

Future<void> tapKey(WidgetTester tester, String key) async {
  await tester.ensureVisible(find.byKey(Key(key)));
  await tester.pump();
  await tester.tap(find.byKey(Key(key)));
  await tester.pumpAndSettle();
}

Finder filledStars(String area) => find.descendant(
  of: find.byKey(Key(area)),
  matching: find.byIcon(Icons.star_rounded),
);

void main() {
  group('ficha: vistas y puntuación', () {
    testWidgets('marcar como vista guarda sin puntuación y se puede quitar', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);

      expect(find.text('Marcar como vista'), findsOneWidget);
      await tapKey(tester, 'detail_watched_button');

      expect(api.bodies['PUT /api/v1/watched/157336'], {
        'title': 'Interstellar',
        'poster_path': '/p157336.jpg',
      });
      expect(find.text('Quitar de vistas'), findsOneWidget);
      expect(
        find.byKey(const Key('detail_clear_rating_button')),
        findsNothing,
        reason: 'vista sin puntuar: no hay puntuación que quitar',
      );

      // Sin puntuación, quitar de vistas no pide confirmación.
      await tapKey(tester, 'detail_watched_button');
      expect(find.byKey(const Key('unwatch_dialog')), findsNothing);
      expect(api.calls, contains('DELETE /api/v1/watched/157336'));
      expect(api.watched, isEmpty);
      expect(find.text('Marcar como vista'), findsOneWidget);
    });

    testWidgets('puntuar marca como vista; cambiar la nota usa la misma fila', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);

      await tapKey(tester, 'detail_star_4');

      expect((api.bodies['PUT /api/v1/watched/157336']! as Map)['rating'], 4);
      expect(find.text('Quitar de vistas'), findsOneWidget);
      expect(api.watched, hasLength(1));
      expect(api.watched.single['rating'], 4);
      expect(
        find.byKey(const Key('detail_clear_rating_button')),
        findsOneWidget,
      );

      await tapKey(tester, 'detail_star_2');
      expect(api.watched, hasLength(1), reason: 'no duplica la fila');
      expect(api.watched.single['rating'], 2);
    });

    testWidgets('quitar solo la puntuación conserva la película como vista', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);
      await tapKey(tester, 'detail_star_5');

      await tapKey(tester, 'detail_clear_rating_button');

      expect(api.calls, contains('DELETE /api/v1/watched/157336/rating'));
      expect(api.calls, isNot(contains('DELETE /api/v1/watched/157336')));
      expect(api.watched, hasLength(1));
      expect(api.watched.single['rating'], isNull);
      expect(find.text('Quitar de vistas'), findsOneWidget);
      expect(find.byKey(const Key('detail_clear_rating_button')), findsNothing);
    });

    testWidgets(
      'quitar de vistas una película puntuada avisa y solo elimina si se confirma',
      (tester) async {
        final api = completedUser();
        await pumpApp(tester, api, loggedIn: true);
        await openInterstellar(tester);
        await tapKey(tester, 'detail_star_3');

        await tapKey(tester, 'detail_watched_button');

        expect(find.byKey(const Key('unwatch_dialog')), findsOneWidget);
        expect(
          find.text('Quitar de vistas también eliminará tu puntuación.'),
          findsOneWidget,
        );

        await tester.tap(find.byKey(const Key('unwatch_cancel_button')));
        await tester.pumpAndSettle();
        expect(api.calls, isNot(contains('DELETE /api/v1/watched/157336')));
        expect(api.watched.single['rating'], 3);

        await tapKey(tester, 'detail_watched_button');
        await tester.tap(find.byKey(const Key('unwatch_confirm_button')));
        await tester.pumpAndSettle();
        expect(api.calls, contains('DELETE /api/v1/watched/157336'));
        expect(api.watched, isEmpty);
        expect(find.text('Marcar como vista'), findsOneWidget);
      },
    );

    testWidgets('si el backend falla se avisa y el estado no cambia', (
      tester,
    ) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);
      await openInterstellar(tester);
      api.failWatched = true;

      await tapKey(tester, 'detail_star_4');

      expect(
        find.text('No se pudo guardar el cambio. Inténtalo de nuevo.'),
        findsOneWidget,
      );
      expect(find.text('Marcar como vista'), findsOneWidget);
      expect(find.byKey(const Key('detail_clear_rating_button')), findsNothing);
    });

    testWidgets('en inglés los textos y tooltips se traducen', (tester) async {
      final api = completedUser();
      await pumpApp(
        tester,
        api,
        loggedIn: true,
        prefs: const {'settings.locale': 'en'},
      );
      await openInterstellar(tester);

      expect(find.text('Mark as watched'), findsOneWidget);
      expect(find.text('Your rating'), findsOneWidget);
      await tapKey(tester, 'detail_star_2');
      await tapKey(tester, 'detail_watched_button');
      expect(
        find.text('Removing from watched will also delete your rating.'),
        findsOneWidget,
      );
    });
  });

  group('Mi perfil: vistas', () {
    testWidgets('lista las vistas con su puntuación y permite editarla', (
      tester,
    ) async {
      final api = completedUser(
        initialWatched: [
          watchedItem(157336, 'Interstellar', rating: 5),
          watchedItem(603, 'The Matrix'),
        ],
      );
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      expect(find.byKey(const Key('profile_watched_157336')), findsOneWidget);
      expect(find.byKey(const Key('profile_watched_603')), findsOneWidget);
      expect(filledStars('profile_watched_157336'), findsNWidgets(5));
      expect(filledStars('profile_watched_603'), findsNothing);

      await tapKey(tester, 'watched_603_star_2');
      expect(
        api.watched.firstWhere((w) => w['tmdb_movie_id'] == 603)['rating'],
        2,
      );
      expect(filledStars('profile_watched_603'), findsNWidgets(2));

      await tapKey(tester, 'watched_157336_clear_rating');
      expect(api.calls, contains('DELETE /api/v1/watched/157336/rating'));
      expect(filledStars('profile_watched_157336'), findsNothing);
      expect(
        find.byKey(const Key('profile_watched_157336')),
        findsOneWidget,
        reason: 'sin nota sigue vista',
      );
    });

    testWidgets('quitar de vistas una puntuada pide confirmación', (
      tester,
    ) async {
      final api = completedUser(
        initialWatched: [
          watchedItem(157336, 'Interstellar', rating: 4),
          watchedItem(603, 'The Matrix'),
        ],
      );
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      // Sin puntuación: directo.
      await tapKey(tester, 'remove_watched_603');
      expect(find.byKey(const Key('unwatch_dialog')), findsNothing);
      expect(find.byKey(const Key('profile_watched_603')), findsNothing);

      // Con puntuación: avisa.
      await tapKey(tester, 'remove_watched_157336');
      expect(find.byKey(const Key('unwatch_dialog')), findsOneWidget);
      await tester.tap(find.byKey(const Key('unwatch_confirm_button')));
      await tester.pumpAndSettle();
      expect(api.watched, isEmpty);
      expect(find.byKey(const Key('no_watched')), findsOneWidget);
    });

    testWidgets('quitar una favorita no toca su estado de vista ni su nota', (
      tester,
    ) async {
      // 603 es favorita y además está vista con 5 estrellas.
      final api = completedUser(
        initialWatched: [watchedItem(603, 'The Matrix', rating: 5)],
      );
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      await tapKey(tester, 'remove_favorite_603');

      expect(api.calls, contains('DELETE /api/v1/likes/603'));
      expect(find.byKey(const Key('profile_favorite_603')), findsNothing);
      expect(api.watched.single['rating'], 5);
      expect(find.byKey(const Key('profile_watched_603')), findsOneWidget);
      expect(filledStars('profile_watched_603'), findsNWidgets(5));
    });

    testWidgets('si la lista no carga se avisa y se puede reintentar', (
      tester,
    ) async {
      final api = completedUser(
        initialWatched: [watchedItem(603, 'The Matrix', rating: 3)],
      )..failWatched = true;
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);
      expect(find.byKey(const Key('watched_error')), findsOneWidget);

      api.failWatched = false;
      await tester.ensureVisible(find.text('Reintentar').last);
      await tester.tap(find.text('Reintentar').last);
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('profile_watched_603')), findsOneWidget);
    });
  });

  group('feedback sobre recomendaciones', () {
    testWidgets(
      'en el resultado: elegir, cambiar y retirar "Me interesa" / "No me interesa"',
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
        await tester.pump(const Duration(milliseconds: 100));
        await tester.pump(const Duration(seconds: 2));
        await tester.pumpAndSettle();

        expect(find.byKey(const Key('recommendation_result')), findsOneWidget);
        expect(find.text('Me interesa'), findsOneWidget);
        expect(find.text('No me interesa'), findsOneWidget);
        expect(find.byIcon(Icons.thumb_up), findsNothing);

        await tapKey(tester, 'feedback_interested');
        expect(api.bodies['PUT /api/v1/recommendations/req-1/feedback'], {
          'interested': true,
        });
        expect(find.byIcon(Icons.thumb_up), findsOneWidget);

        await tapKey(tester, 'feedback_not_interested'); // cambia de opinión
        expect(api.bodies['PUT /api/v1/recommendations/req-1/feedback'], {
          'interested': false,
        });
        expect(find.byIcon(Icons.thumb_down), findsOneWidget);
        expect(find.byIcon(Icons.thumb_up), findsNothing);

        await tapKey(tester, 'feedback_not_interested'); // la retira
        expect(
          api.calls,
          contains('DELETE /api/v1/recommendations/req-1/feedback'),
        );
        expect(find.byIcon(Icons.thumb_down), findsNothing);
        expect(api.requests.first['feedback'], isNull);
        // Nunca pide una explicación.
        expect(
          find.descendant(
            of: find.byKey(const Key('recommendation_result')),
            matching: find.byType(TextField),
          ),
          findsNothing,
        );
      },
    );

    testWidgets(
      'en el historial: muestra el feedback guardado y permite editarlo o retirarlo sin perder entradas',
      (tester) async {
        final api = completedUser(
          initialRequests: [
            FakeApi.request(
              'req-a',
              'COMPLETED',
              recommendation: FakeApi.recommendedMovie,
              feedback: false,
            ),
            FakeApi.request(
              'req-b',
              'COMPLETED',
              recommendation: {
                ...FakeApi.recommendedMovie,
                'tmdb_movie_id': 329865,
                'title': 'Arrival',
              },
              createdAt: DateTime.now().subtract(const Duration(days: 1)),
            ),
          ],
        );
        await pumpApp(tester, api, loggedIn: true);
        await openProfile(tester);

        Finder icon(String request, IconData data) => find.descendant(
          of: find.byKey(Key('history_$request')),
          matching: find.byIcon(data),
        );

        // El feedback guardado se ve al abrir el perfil.
        expect(icon('req-a', Icons.thumb_down), findsOneWidget);
        expect(icon('req-b', Icons.thumb_down), findsNothing);
        expect(icon('req-b', Icons.thumb_up), findsNothing);

        // Editarlo.
        await tapKey(tester, 'history_req-a_feedback_interested');
        expect(api.bodies['PUT /api/v1/recommendations/req-a/feedback'], {
          'interested': true,
        });
        expect(icon('req-a', Icons.thumb_up), findsOneWidget);
        expect(icon('req-a', Icons.thumb_down), findsNothing);

        // Retirarlo.
        await tapKey(tester, 'history_req-a_feedback_interested');
        expect(
          api.calls,
          contains('DELETE /api/v1/recommendations/req-a/feedback'),
        );
        expect(icon('req-a', Icons.thumb_up), findsNothing);

        // El historial sigue con las dos solicitudes y sus películas.
        expect(api.requests, hasLength(2));
        expect(find.byKey(const Key('history_req-a')), findsOneWidget);
        expect(find.byKey(const Key('history_req-b')), findsOneWidget);
        for (final (request, title) in [
          ('req-a', 'Blade Runner 2049'),
          ('req-b', 'Arrival'),
        ]) {
          expect(
            find.descendant(
              of: find.byKey(Key('history_$request')),
              matching: find.text(title),
            ),
            findsOneWidget,
          );
        }
      },
    );

    testWidgets('las solicitudes sin recomendación no ofrecen feedback', (
      tester,
    ) async {
      final api = completedUser(
        initialRequests: [FakeApi.request('req-f', 'FAILED')],
      );
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);

      expect(find.byKey(const Key('history_req-f')), findsOneWidget);
      expect(
        find.byKey(const Key('history_req-f_feedback_interested')),
        findsNothing,
      );
    });

    testWidgets('si guardar el feedback falla se avisa y no cambia', (
      tester,
    ) async {
      final api = completedUser(
        initialRequests: [
          FakeApi.request(
            'req-a',
            'COMPLETED',
            recommendation: FakeApi.recommendedMovie,
            feedback: true,
          ),
        ],
      );
      await pumpApp(tester, api, loggedIn: true);
      await openProfile(tester);
      api.failFeedback = true;

      await tapKey(tester, 'history_req-a_feedback_not_interested');

      expect(
        find.text('No se pudo guardar el cambio. Inténtalo de nuevo.'),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: find.byKey(const Key('history_req-a')),
          matching: find.byIcon(Icons.thumb_up),
        ),
        findsOneWidget,
      );
    });
  });

  group('móvil', () {
    testWidgets('el perfil y la ficha no desbordan con vistas y feedback', (
      tester,
    ) async {
      final api =
          completedUser(
              initialWatched: [
                watchedItem(
                  157336,
                  'Interstellar: un título bastante largo',
                  rating: 4,
                ),
              ],
              initialRequests: [
                FakeApi.request(
                  'req-a',
                  'COMPLETED',
                  recommendation: FakeApi.recommendedMovie,
                  feedback: true,
                ),
              ],
            )
            ..translations[157336] = {
              'es': 'Interstellar: un título bastante largo',
            };
      await pumpApp(tester, api, loggedIn: true, size: const Size(360, 800));
      await openProfile(tester);
      expect(tester.takeException(), isNull);
      // En pantalla angosta las vistas quedan bajo preferencias y favoritas: la
      // lista construye sus secciones de forma perezosa, así que hay que llegar.
      await tester.scrollUntilVisible(
        find.byKey(const Key('profile_watched_157336')),
        300,
        // La página también tiene un carrusel horizontal: se desplaza la lista.
        scrollable: find.byType(Scrollable).first,
      );
      expect(find.byKey(const Key('profile_watched_157336')), findsOneWidget);

      final title = find.descendant(
        of: find.byKey(const Key('profile_watched_157336')),
        matching: find.text('Interstellar: un título bastante largo'),
      );
      await tester.ensureVisible(title);
      await tester.pump();
      await tester.tap(title);
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('detail_star_5')), findsOneWidget);
      expect(tester.takeException(), isNull);
    });
  });
}
