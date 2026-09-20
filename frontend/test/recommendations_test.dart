import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

/// Usuario con el onboarding completo (cinco favoritas y gustos guardados).
FakeApi completedUser({
  Iterable<Map<String, dynamic>> initialRequests = const [],
}) => FakeApi(
  hasPreferences: true,
  favoriteIds: const [603, 27205, 155, 335984, 329865],
  initialRequests: initialRequests,
);

/// Deja correr las respuestas pendientes (los mocks responden en microtareas).
Future<void> flush(WidgetTester tester) async {
  for (var i = 0; i < 5; i++) {
    await tester.pump(const Duration(milliseconds: 20));
  }
}

/// Avanza el reloj lo que tarda el polling y procesa la respuesta.
Future<void> tick(WidgetTester tester, [int seconds = 2]) async {
  await tester.pump(Duration(seconds: seconds));
  await flush(tester);
}

Future<void> request(WidgetTester tester) async {
  await tester.ensureVisible(
    find.byKey(const Key('request_recommendation_button')),
  );
  await tester.pump();
  await tester.tap(find.byKey(const Key('request_recommendation_button')));
  await flush(tester);
}

/// Desmonta la app: cancela el polling pendiente para que el test termine limpio.
Future<void> dispose(WidgetTester tester) =>
    tester.pumpWidget(const SizedBox.shrink());

void main() {
  testWidgets(
    'el formulario aparece con las favoritas necesarias y permite pedir sin completar nada',
    (tester) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);

      expect(find.byKey(const Key('recommendation_form')), findsOneWidget);
      expect(find.text('Pídenos una recomendación'), findsOneWidget);

      await request(tester);

      expect(api.bodies['POST /api/v1/recommendations'], {'locale': 'es'});
      expect(find.byKey(const Key('recommendation_progress')), findsOneWidget);
      await dispose(tester);
    },
  );

  testWidgets(
    'estados sucesivos: pendiente, procesando, reintentando y completada con la explicación',
    (tester) async {
      final api = completedUser()
        ..pollScript = ['PROCESSING', 'RETRYING', 'COMPLETED'];
      await pumpApp(tester, api, loggedIn: true);

      await request(tester);
      // Mientras se procesa: indicador giratorio y un mensaje breve; nada de barra
      // de progreso (no hay avance real) ni etiquetas técnicas de estado.
      expect(find.byKey(const Key('progress_spinner')), findsOneWidget);
      expect(find.byType(LinearProgressIndicator), findsNothing);
      expect(find.byKey(const Key('status_pill_pending')), findsNothing);
      expect(
        find.text('Estamos buscando una película para ti…'),
        findsOneWidget,
      );

      await tick(tester);
      expect(find.byKey(const Key('progress_spinner')), findsOneWidget);
      expect(
        find.text('Estamos buscando la película ideal para ti…'),
        findsOneWidget,
      );

      await tick(tester);
      expect(find.byKey(const Key('progress_spinner')), findsOneWidget);
      expect(
        find.text(
          'Esto está tardando un poco más de lo previsto. Seguimos buscando tu película…',
        ),
        findsOneWidget,
      );

      await tick(tester);
      expect(find.byKey(const Key('recommendation_result')), findsOneWidget);
      expect(find.byKey(const Key('result_title')), findsOneWidget);
      expect(find.text('Blade Runner 2049'), findsWidgets);
      expect(
        find.text(FakeApi.recommendedMovie['reasoning']! as String),
        findsOneWidget,
      );
      // Sin etiqueta de "completada": se muestra la película y su contenido.
      expect(find.byKey(const Key('status_pill_completed')), findsNothing);
      expect(find.text('Completada'), findsNothing);
      expect(find.byKey(const Key('progress_spinner')), findsNothing);
      expect(api.count('GET /api/v1/recommendations/req-1'), 3);

      // Terminó: ya no se consulta más.
      await tick(tester, 30);
      expect(api.count('GET /api/v1/recommendations/req-1'), 3);
    },
  );

  testWidgets('los parámetros elegidos viajan en la solicitud', (tester) async {
    final api = completedUser();
    await pumpApp(tester, api, loggedIn: true);

    await tester.tap(find.byKey(const Key('mood_chip_thrill')));
    await tester.tap(find.text('Corta'));
    await tester.enterText(
      find.byKey(const Key('reco_note_field')),
      '  sin violencia  ',
    );
    await tester.pump();
    await request(tester);

    expect(api.bodies['POST /api/v1/recommendations'], {
      'locale': 'es',
      'mood': 'thrill',
      'duration': 'short',
      'note': 'sin violencia',
    });
    await dispose(tester);
  });

  testWidgets('con la interfaz en inglés se pide la explicación en inglés', (
    tester,
  ) async {
    final api = completedUser();
    await pumpApp(
      tester,
      api,
      loggedIn: true,
      prefs: {'settings.locale': 'en'},
    );

    await request(tester);

    expect(
      (api.bodies['POST /api/v1/recommendations']! as Map)['locale'],
      'en',
    );
    await dispose(tester);
  });

  testWidgets('un ánimo y una duración se pueden deseleccionar', (
    tester,
  ) async {
    final api = completedUser();
    await pumpApp(tester, api, loggedIn: true);

    await tester.tap(find.byKey(const Key('mood_chip_happy')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('mood_chip_happy')));
    await tester.tap(find.text('Larga'));
    await tester.pump();
    await tester.tap(find.text('Larga'));
    await tester.pump();
    await request(tester);

    expect(api.bodies['POST /api/v1/recommendations'], {'locale': 'es'});
    await dispose(tester);
  });

  testWidgets('una solicitud fallida se informa y permite volver a intentar', (
    tester,
  ) async {
    final api = completedUser()..pollScript = ['PROCESSING', 'FAILED'];
    await pumpApp(tester, api, loggedIn: true);

    await request(tester);
    await tick(tester);
    await tick(tester);

    expect(find.byKey(const Key('recommendation_failed')), findsOneWidget);
    expect(find.byKey(const Key('status_pill_failed')), findsOneWidget);
    expect(find.text('No pudimos generar la recomendación'), findsOneWidget);

    await tester.tap(find.byKey(const Key('try_again_button')));
    await flush(tester);
    expect(find.byKey(const Key('recommendation_form')), findsOneWidget);
  });

  testWidgets(
    'recarga: una solicitud en curso se retoma sola y termina mostrando el resultado',
    (tester) async {
      final api = completedUser(
        initialRequests: [FakeApi.request('req-9', 'PROCESSING')],
      )..pollScript = ['COMPLETED'];

      await pumpApp(tester, api, loggedIn: true, settle: false);
      await flush(tester);

      expect(find.byKey(const Key('recommendation_progress')), findsOneWidget);
      expect(find.byKey(const Key('recommendation_form')), findsNothing);
      expect(api.calls, contains('GET /api/v1/recommendations'));
      expect(
        api.calls,
        isNot(contains('POST /api/v1/recommendations')),
        reason: 'no debe crear otra solicitud',
      );

      await tick(tester);
      expect(find.byKey(const Key('recommendation_result')), findsOneWidget);
      expect(find.byKey(const Key('result_title')), findsOneWidget);
      expect(find.text('Blade Runner 2049'), findsWidgets);
    },
  );

  testWidgets(
    'recarga: una solicitud ya terminada no se retoma (queda en el historial)',
    (tester) async {
      final api = completedUser(
        initialRequests: [
          FakeApi.request(
            'req-3',
            'COMPLETED',
            recommendation: FakeApi.recommendedMovie,
          ),
        ],
      );

      await pumpApp(tester, api, loggedIn: true);
      await flush(tester);

      expect(find.byKey(const Key('recommendation_form')), findsOneWidget);
      expect(find.byKey(const Key('recommendation_result')), findsNothing);
    },
  );

  testWidgets('si tarda más de lo habitual se avisa sin dejar de esperar', (
    tester,
  ) async {
    final api = completedUser(
      initialRequests: [
        FakeApi.request(
          'req-7',
          'PENDING',
          createdAt: DateTime.now().subtract(const Duration(minutes: 3)),
        ),
      ],
    )..pollScript = [];

    await pumpApp(tester, api, loggedIn: true, settle: false);
    await flush(tester);

    expect(find.byKey(const Key('progress_slow')), findsOneWidget);
    await dispose(tester);
  });

  testWidgets(
    'errores al pedir: el backend rechaza, hay un error de red o falla el servicio',
    (tester) async {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);

      api.createError = (
        422,
        {
          'error': 'x',
          'code': 'not_enough_favorites',
          'required': 5,
          'current': 4,
        },
      );
      await request(tester);
      expect(
        find.text('Aún no tienes las películas favoritas necesarias.'),
        findsOneWidget,
      );

      api.createError = (400, {'error': 'parámetros inválidos'});
      await request(tester);
      expect(
        find.text('Revisa los datos de tu petición e inténtalo de nuevo.'),
        findsOneWidget,
      );

      api.createError = (
        503,
        {'error': 'no se pudo encolar la solicitud', 'request_id': 'r'},
      );
      await request(tester);
      expect(
        find.text('Ocurrió un error inesperado. Inténtalo de nuevo.'),
        findsOneWidget,
      );

      api.createError = null;
      api.createNetworkFailure = true;
      await request(tester);
      expect(
        find.text('No se pudo conectar con el servidor. Revisa tu conexión.'),
        findsOneWidget,
      );

      // Tras un error el botón sigue disponible y funciona al recuperarse.
      api.createNetworkFailure = false;
      await request(tester);
      expect(find.byKey(const Key('recommendation_progress')), findsOneWidget);
      await dispose(tester);
    },
  );

  testWidgets(
    'se pierde la conexión mientras se espera: se ofrece reintentar y luego termina',
    (tester) async {
      final api = completedUser()
        ..pollNetworkFailures = 5
        ..pollScript = ['COMPLETED'];
      await pumpApp(tester, api, loggedIn: true);

      await request(tester);
      for (var i = 0; i < 5; i++) {
        await tick(tester);
      }

      expect(
        find.text('Perdimos la conexión con el servidor mientras esperábamos.'),
        findsOneWidget,
      );
      expect(find.byKey(const Key('resume_tracking_button')), findsOneWidget);

      await tester.tap(find.byKey(const Key('resume_tracking_button')));
      await flush(tester);
      await tick(tester);

      expect(find.byKey(const Key('recommendation_result')), findsOneWidget);
    },
  );

  testWidgets('si la sesión vence mientras se espera, se vuelve al login', (
    tester,
  ) async {
    final api = completedUser()..pollUnauthorized = true;
    await pumpApp(tester, api, loggedIn: true);

    await request(tester);
    await tick(tester);
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('submit_button')), findsOneWidget);
    expect(find.byKey(const Key('recommendation_progress')), findsNothing);
  });

  testWidgets(
    'Ver ficha muestra la explicación; Nueva recomendación vuelve al formulario',
    (tester) async {
      final api = completedUser()..pollScript = ['COMPLETED'];
      await pumpApp(tester, api, loggedIn: true);
      await request(tester);
      await tick(tester);

      await tester.ensureVisible(find.byKey(const Key('view_details_button')));
      await tester.tap(find.byKey(const Key('view_details_button')));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('detail_reasoning')), findsOneWidget);
      expect(find.byKey(const Key('trailer_button')), findsOneWidget);
      await tester.tap(find.byKey(const Key('detail_close_button')));
      await tester.pumpAndSettle();

      await tester.ensureVisible(
        find.byKey(const Key('new_recommendation_button')),
      );
      await tester.tap(find.byKey(const Key('new_recommendation_button')));
      await flush(tester);
      expect(find.byKey(const Key('recommendation_form')), findsOneWidget);
      // Volver al formulario no pide nada.
      expect(api.count('POST /api/v1/recommendations'), 1);
    },
  );

  testWidgets(
    'sin las favoritas necesarias no hay formulario, solo el bloqueo',
    (tester) async {
      await pumpApp(
        tester,
        FakeApi(hasPreferences: true, favoriteIds: const [603, 27205]),
        loggedIn: true,
      );
      await tester.tap(
        find.byKey(const Key('explore_button')),
        warnIfMissed: false,
      );
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('recommendation_form')), findsNothing);
      expect(find.byKey(const Key('recommendation_gate_card')), findsOneWidget);
    },
  );

  testWidgets(
    'en móvil el formulario, el progreso y el resultado no desbordan',
    (tester) async {
      final api = completedUser()..pollScript = ['COMPLETED'];
      await pumpApp(tester, api, loggedIn: true, size: const Size(390, 900));
      expect(tester.takeException(), isNull);

      await request(tester);
      expect(tester.takeException(), isNull);

      await tick(tester);
      // El resultado está sobre el buscador: se vuelve arriba para verlo.
      await tester.drag(find.byType(Scrollable).first, const Offset(0, 3000));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('recommendation_result')), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );
}
