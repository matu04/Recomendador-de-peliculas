import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/core/locale/locale_controller.dart';
import 'package:movie_recommender/core/providers.dart';
import 'package:movie_recommender/core/widgets/poster_image.dart';
import 'package:movie_recommender/features/recommendations/recommendation.dart';
import 'package:movie_recommender/features/recommendations/recommendations_repository.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/fake_api.dart';

/// Cambia el idioma desde los ajustes de Mi perfil, sin cerrar sesión.
Future<void> _switchLanguage(WidgetTester tester, String label) async {
  await tester.tap(find.byKey(const Key('profile_settings_button')));
  await tester.pumpAndSettle();
  await tester.tap(find.text(label));
  await tester.pumpAndSettle();
  await tester.tap(
    find.byType(ModalBarrier).last,
    warnIfMissed: false,
  ); // cierra la hoja
  await tester.pumpAndSettle();
}

Future<void> _openHistoryRow(WidgetTester tester) async {
  final row = find.byKey(const Key('history_req-1'));
  await tester.ensureVisible(row);
  await tester.pump();
  await tester.tap(row);
}

Future<void> _openTab(WidgetTester tester, String label) async {
  await tester.tap(find.text(label).first);
  await tester.pumpAndSettle();
}

const _spanish =
    'Porque te gustan los mundos futuristas y las historias que invitan a pensar.';
const _english =
    'Because you like futuristic worlds and stories that make you think.';

FakeApi _userWithHistory() => FakeApi(
  hasPreferences: true,
  favoriteIds: const [603, 27205, 155, 335984, 329865],
  initialRequests: [
    FakeApi.request(
      'req-1',
      'COMPLETED',
      recommendation: FakeApi.recommendedMovie,
    ),
  ],
);

void main() {
  const desktop = Size(1280, 6000);

  group('pósters en inglés', () {
    testWidgets('se piden una sola vez por película y no dependen del idioma', (
      tester,
    ) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205, 155, 335984, 329865],
      );
      await pumpApp(tester, api, loggedIn: true, size: desktop);

      // Destacadas y buscador muestran la misma película: una sola consulta.
      expect(api.count('GET /api/v1/movies/603/poster'), 1);

      await _openTab(tester, 'Mi perfil');
      await _switchLanguage(tester, 'English');
      await _openTab(tester, 'Home');

      expect(api.count('GET /api/v1/movies/603/poster'), 1);
      expect(api.languages.last, 'en'); // los títulos sí cambian de idioma
    });

    testWidgets('si el póster no se puede resolver la película sigue visible', (
      tester,
    ) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205, 155, 335984, 329865],
      )..failPoster = true;
      await pumpApp(tester, api, loggedIn: true, size: desktop);

      expect(find.byKey(const Key('featured_movie_603')), findsOneWidget);
    });

    test('la URL del póster usa el tamaño pedido', () {
      expect(
        posterUrl('/en603.jpg', PosterSize.w342),
        endsWith('/w342/en603.jpg'),
      );
      expect(posterUrl(null, PosterSize.w342), isNull);
      expect(posterUrl('', PosterSize.w342), isNull);
    });
  });

  group('idioma predeterminado', () {
    Future<ProviderContainer> containerWith(Map<String, Object> prefs) async {
      SharedPreferences.setMockInitialValues(prefs);
      final sharedPreferences = await SharedPreferences.getInstance();
      final container = ProviderContainer(
        overrides: [
          sharedPreferencesProvider.overrideWithValue(sharedPreferences),
        ],
      );
      addTearDown(container.dispose);
      return container;
    }

    test(
      'sin preferencia guardada es español, aunque el dispositivo use otro',
      () async {
        final container = await containerWith({});
        expect(container.read(localeControllerProvider), const Locale('es'));
      },
    );

    test('la preferencia guardada se conserva, también en inglés', () async {
      final container = await containerWith({'settings.locale': 'en'});
      expect(container.read(localeControllerProvider), const Locale('en'));
    });

    test('un valor guardado no soportado vuelve al español', () async {
      final container = await containerWith({'settings.locale': 'fr'});
      expect(container.read(localeControllerProvider), const Locale('es'));
    });

    test('elegir inglés se guarda para la próxima vez', () async {
      final container = await containerWith({});
      await container
          .read(localeControllerProvider.notifier)
          .setLocale(const Locale('en'));
      final reopened = ProviderContainer(
        overrides: [
          sharedPreferencesProvider.overrideWithValue(
            await SharedPreferences.getInstance(),
          ),
        ],
      );
      addTearDown(reopened.dispose);
      expect(reopened.read(localeControllerProvider), const Locale('en'));
    });
  });

  group('explicación de una recomendación ya generada', () {
    testWidgets('se traduce al cambiar de idioma y se reutiliza al volver', (
      tester,
    ) async {
      final api = _userWithHistory()..translationPendingPolls = 1;
      await pumpApp(tester, api, loggedIn: true, size: desktop);
      await _openTab(tester, 'Mi perfil');

      // En español se ve la explicación original.
      await _openHistoryRow(tester);
      await tester.pumpAndSettle();
      expect(_text(tester, 'detail_reasoning'), _spanish);
      await tester.tap(find.byKey(const Key('detail_close_button')));
      await tester.pumpAndSettle();

      // En inglés: primero el aviso (nunca el texto en español), luego la traducción.
      await _switchLanguage(tester, 'English');
      await _openHistoryRow(tester);
      await tester.pump();
      await tester.pump();
      expect(find.byKey(const Key('reasoning_translating')), findsOneWidget);
      expect(find.text(_spanish), findsNothing);
      await tester.pump(reasoningPollInterval);
      await tester.pumpAndSettle();
      expect(_text(tester, 'detail_reasoning'), _english);
      await tester.tap(find.byKey(const Key('detail_close_button')));
      await tester.pumpAndSettle();

      // Vuelta al español: sin esperas ni nuevas traducciones.
      await _switchLanguage(tester, 'Español');
      await _openHistoryRow(tester);
      await tester.pumpAndSettle();
      expect(_text(tester, 'detail_reasoning'), _spanish);
      expect(api.generatedTranslations, {'req-1:en'});
    });

    test('solo se muestra si está en el idioma pedido y lista', () {
      const ready = RecommendedMovie(
        tmdbMovieId: 1,
        title: 'x',
        reasoning: 'texto',
        reasoningLanguage: 'es',
      );
      expect(ready.hasReasoningIn('es'), isTrue);
      expect(ready.hasReasoningIn('en'), isFalse);
      const pending = RecommendedMovie(
        tmdbMovieId: 1,
        title: 'x',
        reasoning: '',
        reasoningLanguage: 'en',
        reasoningStatus: ReasoningStatus.pending,
      );
      expect(pending.hasReasoningIn('en'), isFalse);
      expect(ReasoningStatus.fromApi(null), ReasoningStatus.ready);
      expect(ReasoningStatus.fromApi('FAILED'), ReasoningStatus.failed);
    });
  });
}

String? _text(WidgetTester tester, String key) =>
    tester.widget<Text>(find.byKey(Key(key))).data;
