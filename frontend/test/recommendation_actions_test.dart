import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/features/home/home_page.dart';
import 'package:movie_recommender/features/recommendations/section_reveal.dart';

import 'support/fake_api.dart';

const _five = [603, 27205, 155, 335984, 329865];
const _desktop = Size(1280, 3000);
const _phone = Size(390, 844);

const _movieA = FakeApi.recommendedMovie;
const _movieB = {
  'tmdb_movie_id': 27205,
  'title': 'Inception',
  'poster_path': '/p27205.jpg',
  'reasoning': 'Otra explicación, propia de esta película.',
  'reasoning_language': 'es',
  'translation_status': 'READY',
};

FakeApi _user({List<String> script = const ['COMPLETED']}) =>
    FakeApi(hasPreferences: true, favoriteIds: _five)
      ..pollScript = [...script]
      ..nextRecommendations.addAll([_movieA, _movieB]);

/// Deja terminar el desplazamiento hacia el bloque: un cuadro para que arranque,
/// lo que dura, y unos cuadros más para que la acción siguiente se procese.
Future<void> _reveal(WidgetTester tester) async {
  await tester.pump();
  await tester.pump(sectionRevealDuration);
  await _pump(tester);
}

Future<void> _pump(WidgetTester tester, [int ms = 20, int times = 5]) async {
  for (var i = 0; i < times; i++) {
    await tester.pump(Duration(milliseconds: ms));
  }
}

/// Pide una recomendación con criterios y espera al resultado.
Future<void> _requestWithCriteria(WidgetTester tester) async {
  await tester.tap(find.byKey(const Key('mood_chip_scare')));
  await tester.tap(find.byKey(const Key('duration_selector')).first);
  await tester.enterText(
    find.byKey(const Key('reco_note_field')),
    'algo corto y tenso',
  );
  final submit = find.byKey(const Key('request_recommendation_button'));
  await tester.ensureVisible(submit);
  await tester.pump();
  await tester.tap(submit);
  await _waitForResult(tester);
}

/// Deja pasar el desplazamiento hacia el bloque, la creación de la solicitud y el
/// primer sondeo (cada 2 s) hasta que aparece el resultado.
Future<void> _waitForResult(WidgetTester tester) async {
  await _reveal(tester);
  await _pump(tester);
  for (var i = 0; i < 2; i++) {
    await tester.pump(const Duration(seconds: 2));
    await _pump(tester);
  }
}

Map<String, dynamic> _lastCreateBody(FakeApi api) =>
    api.bodies['POST /api/v1/recommendations']! as Map<String, dynamic>;

Finder _key(String key) => find.byKey(Key(key));

Finder get _pageScrollable => find
    .descendant(
      of: find.descendant(
        of: find.byType(HomePage),
        matching: find.byType(ListView),
      ),
      matching: find.byType(Scrollable),
    )
    .first;

/// Desplaza la página hasta el widget (las filas se construyen de forma perezosa,
/// así que primero hay que acercarse) y lo deja a la vista.
Future<void> _scrollTo(WidgetTester tester, String key) async {
  for (var i = 0; i < 40 && _key(key).evaluate().isEmpty; i++) {
    await tester.drag(_pageScrollable, const Offset(0, -200));
    await tester.pump();
  }
  await tester.ensureVisible(_key(key));
  await tester.pump();
}

void main() {
  group('tarjeta de resultado: distribución de los botones', () {
    testWidgets('escritorio: fila 1 opinión y ficha; fila 2 dos acciones', (
      tester,
    ) async {
      await pumpApp(tester, _user(), loggedIn: true, size: _desktop);
      await tester.tap(_key('request_recommendation_button'));
      await _waitForResult(tester);

      final interested = tester.getRect(_key('feedback_interested'));
      final repeat = tester.getRect(_key('repeat_criteria_button'));
      final another = tester.getRect(_key('new_recommendation_button'));

      // "Ver ficha" está en la misma fila (el mismo Wrap) que "Me interesa". Se
      // comprueba la estructura y no las posiciones: el tipo de letra de los tests
      // ensancha los botones y los haría saltar de línea.
      final firstRow = find
          .ancestor(
            of: _key('view_details_button'),
            matching: find.byType(Wrap),
          )
          .first;
      expect(
        find.descendant(of: firstRow, matching: _key('feedback_interested')),
        findsOneWidget,
      );
      // Debajo, dos botones uno al lado del otro.
      expect(repeat.top, greaterThan(interested.bottom));
      expect((repeat.top - another.top).abs(), lessThan(1));
      expect(repeat.right, lessThan(another.left));
      expect(find.text('Repetir criterios'), findsOneWidget);
      expect(find.text('Nueva recomendación'), findsOneWidget);
      // "Repetir criterios" conserva el icono de girar.
      expect(
        find.descendant(
          of: _key('repeat_criteria_button'),
          matching: find.byIcon(Icons.refresh_rounded),
        ),
        findsOneWidget,
      );
      // "Ver ficha" mantiene su estilo: el FilledButton del tema, sin estilo propio.
      final viewDetails = tester.widget<FilledButton>(
        _key('view_details_button'),
      );
      expect(viewDetails.style, isNull);
      expect(
        find.descendant(
          of: _key('view_details_button'),
          matching: find.byIcon(Icons.movie_outlined),
        ),
        findsOneWidget,
      );
    });

    testWidgets('celular: sin desbordes, dentro de la pantalla y táctiles', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _phone);
      final submit = _key('request_recommendation_button');
      await tester.ensureVisible(submit);
      await tester.pump();
      await tester.tap(submit);
      await _waitForResult(tester);

      for (final key in [
        'feedback_interested',
        'view_details_button',
        'repeat_criteria_button',
        'new_recommendation_button',
      ]) {
        await _scrollTo(tester, key);
        final rect = tester.getRect(_key(key));
        expect(rect.left, greaterThanOrEqualTo(0), reason: key);
        expect(rect.right, lessThanOrEqualTo(_phone.width), reason: key);
        expect(rect.height, greaterThanOrEqualTo(48), reason: key);
      }
      final repeat = tester.getRect(_key('repeat_criteria_button'));
      final another = tester.getRect(_key('new_recommendation_button'));
      expect((repeat.top - another.top).abs(), lessThan(1)); // lado a lado
      expect(repeat.right, lessThan(another.left));
      expect(tester.takeException(), isNull);
    });

    testWidgets('en inglés los botones nuevos están traducidos', (
      tester,
    ) async {
      await pumpApp(
        tester,
        _user(),
        prefs: {'settings.locale': 'en'},
        loggedIn: true,
        size: _desktop,
      );
      await tester.tap(_key('request_recommendation_button'));
      await _waitForResult(tester);

      expect(find.text('Repeat criteria'), findsOneWidget);
      expect(find.text('New recommendation'), findsOneWidget);
      expect(find.text('Repetir criterios'), findsNothing);
    });
  });

  group('Repetir criterios', () {
    testWidgets('pide otra película con los criterios de la solicitud, no del '
        'formulario, y la anterior queda en el historial', (tester) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _desktop);
      await tester.tap(_key('mood_chip_scare'));
      await tester.enterText(
        _key('reco_note_field'),
        'nota escrita en el formulario',
      );
      await tester.tap(_key('request_recommendation_button'));
      await _reveal(tester);
      await _pump(tester);
      expect(api.count('POST /api/v1/recommendations'), 1);
      expect(_lastCreateBody(api)['note'], 'nota escrita en el formulario');

      // Lo que el servidor guardó manda: se cambia a propósito antes de que el
      // cliente lo lea, para comprobar que se usan SUS criterios (y su idioma) y no
      // lo que se escribió en el formulario.
      api.requests.first['params'] = {
        'mood': 'scare',
        'duration': 'short',
        'note': 'criterio guardado por el servidor',
        'locale': 'en',
      };
      await tester.pump(const Duration(seconds: 2));
      await _pump(tester);
      await tester.pump(const Duration(seconds: 1));
      final firstTitle = tester.widget<Text>(_key('result_title')).data;

      api.pollScript = ['COMPLETED'];
      await tester.tap(_key('repeat_criteria_button'));
      await _waitForResult(tester);

      expect(api.count('POST /api/v1/recommendations'), 2);
      final body = _lastCreateBody(api);
      expect(body['mood'], 'scare');
      expect(body['duration'], 'short');
      expect(body['note'], 'criterio guardado por el servidor');
      expect(body['locale'], 'en');
      // Película y explicación nuevas, no el resultado anterior.
      expect(tester.widget<Text>(_key('result_title')).data, isNot(firstTitle));
      expect(find.text(_movieB['reasoning']! as String), findsOneWidget);
      expect(find.text(_movieA['reasoning']! as String), findsNothing);
      // La anterior sigue en el historial, intacta.
      expect(api.requests.length, 2);
      expect(
        (api.requests.last['recommendation']! as Map)['tmdb_movie_id'],
        _movieA['tmdb_movie_id'],
      );
    });

    testWidgets('toques repetidos no crean solicitudes duplicadas', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _desktop);
      await tester.tap(_key('request_recommendation_button'));
      await _waitForResult(tester);
      expect(api.count('POST /api/v1/recommendations'), 1);

      api.pollScript = ['PROCESSING'];
      final repeat = _key('repeat_criteria_button');
      await tester.tap(repeat);
      await tester.tap(repeat, warnIfMissed: false);
      await tester.tap(repeat, warnIfMissed: false);
      await _reveal(tester);
      await _pump(tester);
      // Con la solicitud en curso ya no hay botón que tocar.
      expect(repeat, findsNothing);
      await _pump(tester);

      expect(api.count('POST /api/v1/recommendations'), 2);
      expect(_key('recommendation_progress'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('si falla, el resultado actual no se pierde y se avisa', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _desktop);
      await tester.tap(_key('request_recommendation_button'));
      await _waitForResult(tester);

      api.createError = (500, {'error': 'error interno'});
      await tester.tap(_key('repeat_criteria_button'));
      await _reveal(tester);
      await _pump(tester);

      expect(_key('result_title'), findsOneWidget);
      expect(_key('reco_error'), findsOneWidget);
    });

    testWidgets('desde el historial usa los criterios históricos de esa '
        'recomendación', (tester) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: _five,
        initialRequests: [
          FakeApi.request(
            'req-h',
            'COMPLETED',
            recommendation: _movieA,
            params: {
              'mood': 'sad',
              'duration': 'long',
              'note': 'criterio histórico',
              'locale': 'en',
            },
          ),
        ],
      )..pollScript = ['PROCESSING'];
      await pumpApp(tester, api, loggedIn: true, size: _desktop);
      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();

      await tester.tap(_key('history_req-h'));
      await tester.pumpAndSettle();
      await tester.tap(_key('detail_repeat_criteria_button'));
      await _pump(tester);
      await tester.pump(const Duration(milliseconds: 500));

      final body = _lastCreateBody(api);
      expect(body['mood'], 'sad');
      expect(body['duration'], 'long');
      expect(body['note'], 'criterio histórico');
      expect(body['locale'], 'en');
      expect(api.count('POST /api/v1/recommendations'), 1);
      // Se pasa a Inicio, donde se ve el progreso; la original sigue en el historial.
      expect(_key('recommendation_progress'), findsOneWidget);
      expect(api.requests.any((r) => r['request_id'] == 'req-h'), isTrue);
      await tester.pumpWidget(const SizedBox.shrink());
    });
  });

  group('Nueva recomendación', () {
    testWidgets('vuelve al formulario editable sin pedir nada', (tester) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _desktop);
      await _requestWithCriteria(tester);
      expect(api.count('POST /api/v1/recommendations'), 1);

      await tester.tap(_key('new_recommendation_button'));
      await _pump(tester);
      await _reveal(tester);

      expect(_key('recommendation_form'), findsOneWidget);
      expect(_key('result_title'), findsNothing);
      expect(api.count('POST /api/v1/recommendations'), 1);
      // El formulario está vacío y se puede editar.
      await tester.tap(_key('mood_chip_happy'));
      await tester.pump();
      expect(
        tester.widget<ChoiceChip>(_key('mood_chip_happy')).selected,
        isTrue,
      );
      // Favoritas e historial siguen ahí.
      expect(api.likes.length, 5);
      expect(api.requests.length, 1);
    });
  });

  group('desplazamiento en celulares (tests de widgets, no el navegador real)', () {
    Finder scrollable() => find
        .descendant(of: find.byType(HomePage), matching: find.byType(ListView))
        .first;
    double offset(WidgetTester tester) => tester
        .state<ScrollableState>(
          find
              .descendant(of: scrollable(), matching: find.byType(Scrollable))
              .first,
        )
        .position
        .pixels;

    /// El bloque de recomendación con su borde superior dentro de la pantalla.
    void expectSectionVisible(WidgetTester tester, String key) {
      expect(_key(key), findsOneWidget, reason: '$key debe estar a la vista');
      final top = tester.getTopLeft(_key(key)).dy;
      expect(
        top,
        greaterThanOrEqualTo(0),
        reason: '$key no debe quedar arriba',
      );
      expect(top, lessThan(_phone.height), reason: '$key no debe quedar abajo');
    }

    testWidgets('al pedir con el botón al final del formulario, el progreso '
        'queda a la vista y el desplazamiento es continuo', (tester) async {
      final api = _user(script: ['PROCESSING']);
      await pumpApp(tester, api, loggedIn: true, size: _phone);
      final submit = _key('request_recommendation_button');
      await tester.ensureVisible(submit);
      await tester.pump();
      final start = offset(tester);
      expect(start, greaterThan(0));

      await tester.tap(submit);
      // Muestreo cuadro a cuadro: el desplazamiento nunca salta ni retrocede.
      var previous = start;
      var largestStep = 0.0;
      for (var i = 0; i < 30; i++) {
        await tester.pump(const Duration(milliseconds: 16));
        final now = offset(tester);
        expect(now, lessThanOrEqualTo(previous + 0.01), reason: 'sube y baja');
        largestStep = largestStep > previous - now
            ? largestStep
            : previous - now;
        previous = now;
      }
      // Ningún cuadro recorre la distancia entera: es una animación, no un salto.
      expect(largestStep, lessThan((start - previous) * 0.6));
      await _pump(tester);

      expectSectionVisible(tester, 'recommendation_progress');
      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('"Repetir criterios" desde el final del resultado tampoco '
        'teletransporta', (tester) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _phone);
      final submit = _key('request_recommendation_button');
      await tester.ensureVisible(submit);
      await tester.pump();
      await tester.tap(submit);
      await _waitForResult(tester);

      api.pollScript = ['PROCESSING'];
      final repeat = _key('repeat_criteria_button');
      await _scrollTo(tester, 'repeat_criteria_button');
      await tester.tap(repeat);
      await _reveal(tester);
      await _pump(tester);

      expectSectionVisible(tester, 'recommendation_progress');
      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('"Nueva recomendación" deja el formulario a la vista', (
      tester,
    ) async {
      final api = _user();
      await pumpApp(tester, api, loggedIn: true, size: _phone);
      final submit = _key('request_recommendation_button');
      await tester.ensureVisible(submit);
      await tester.pump();
      await tester.tap(submit);
      await _waitForResult(tester);

      final another = _key('new_recommendation_button');
      await _scrollTo(tester, 'new_recommendation_button');
      await tester.tap(another);
      await _reveal(tester);
      await _pump(tester);

      expectSectionVisible(tester, 'recommendation_form');
    });

    testWidgets('si el bloque ya se ve, no se mueve la pantalla', (
      tester,
    ) async {
      final api = _user(script: ['PROCESSING']);
      await pumpApp(tester, api, loggedIn: true, size: _phone);
      // Sin desplazarse: el formulario empieza a la vista.
      final before = offset(tester);
      await tester.tap(_key('mood_chip_happy'));
      await tester.pump();
      await tester.tap(
        _key('request_recommendation_button'),
        warnIfMissed: false,
      );
      await _reveal(tester);
      expect(offset(tester), before);
      await tester.pumpWidget(const SizedBox.shrink());
    });
  });
}
