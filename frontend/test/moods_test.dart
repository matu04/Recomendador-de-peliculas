import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

FakeApi completedUser() => FakeApi(
  hasPreferences: true,
  favoriteIds: const [603, 27205, 155, 335984, 329865],
);

/// Los diez estados de ánimo: valor que valida el backend, español e inglés.
const _moods = <(String, String, String)>[
  ('happy', 'Alegre', 'Happy'),
  ('sad', 'Triste', 'Sad'),
  ('romantic', 'Romántico', 'Romantic'),
  ('nostalgic', 'Nostálgico', 'Nostalgic'),
  ('relaxed', 'Relajado', 'Relaxed'),
  ('adventurous', 'Aventurero', 'Adventurous'),
  ('reflective', 'Reflexivo', 'Reflective'),
  ('laugh', 'Con ganas de reír', 'In the mood for a laugh'),
  ('thrill', 'Con ganas de adrenalina', 'In the mood for a thrill'),
  ('scare', 'Con ganas de pasar miedo', 'In the mood for a scare'),
];

Future<void> requestNow(WidgetTester tester) async {
  await tester.ensureVisible(
    find.byKey(const Key('request_recommendation_button')),
  );
  await tester.pump();
  await tester.tap(find.byKey(const Key('request_recommendation_button')));
  for (var i = 0; i < 5; i++) {
    await tester.pump(const Duration(milliseconds: 20));
  }
}

void main() {
  testWidgets('hay diez estados de ánimo con sus textos en español', (
    tester,
  ) async {
    await pumpApp(tester, completedUser(), loggedIn: true);

    for (final (id, es, _) in _moods) {
      expect(find.byKey(Key('mood_chip_$id')), findsOneWidget, reason: id);
      expect(find.text(es), findsOneWidget, reason: es);
    }
    expect(
      find.byWidgetPredicate(
        (w) =>
            w.key is ValueKey<String> &&
            (w.key! as ValueKey<String>).value.startsWith('mood_chip_'),
      ),
      findsNWidgets(10),
    );
  });

  testWidgets('y en inglés', (tester) async {
    await pumpApp(
      tester,
      completedUser(),
      loggedIn: true,
      prefs: const {'settings.locale': 'en'},
    );

    for (final (_, _, en) in _moods) {
      expect(find.text(en), findsOneWidget, reason: en);
    }
  });

  testWidgets('cada ánimo viaja al backend con su valor interno', (
    tester,
  ) async {
    for (final (id, _, _) in _moods) {
      final api = completedUser();
      await pumpApp(tester, api, loggedIn: true);

      await tester.tap(find.byKey(Key('mood_chip_$id')));
      await tester.pump();
      await requestNow(tester);

      expect(
        (api.bodies['POST /api/v1/recommendations'] as Map)['mood'],
        id,
        reason: id,
      );
      await tester.pumpWidget(const SizedBox.shrink());
    }
  });

  testWidgets('"Barbie" en el campo libre viaja como nota, junto al ánimo', (
    tester,
  ) async {
    final api = completedUser();
    await pumpApp(tester, api, loggedIn: true);

    await tester.tap(find.byKey(const Key('mood_chip_scare')));
    await tester.enterText(find.byKey(const Key('reco_note_field')), 'Barbie');
    await tester.pump();
    await requestNow(tester);

    expect(api.bodies['POST /api/v1/recommendations'], {
      'locale': 'es',
      'mood': 'scare',
      'note': 'Barbie',
    });
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('el ánimo sigue siendo opcional y de selección única', (
    tester,
  ) async {
    final api = completedUser();
    await pumpApp(tester, api, loggedIn: true);

    // Elegir otro reemplaza al anterior; tocarlo de nuevo lo deselecciona.
    await tester.tap(find.byKey(const Key('mood_chip_sad')));
    await tester.tap(find.byKey(const Key('mood_chip_laugh')));
    await tester.pump();
    bool selected(String id) =>
        tester.widget<ChoiceChip>(find.byKey(Key('mood_chip_$id'))).selected;
    expect(selected('sad'), isFalse);
    expect(selected('laugh'), isTrue);
    await tester.tap(find.byKey(const Key('mood_chip_laugh')));
    await tester.pump();
    expect(selected('laugh'), isFalse);

    await requestNow(tester);
    expect(
      (api.bodies['POST /api/v1/recommendations'] as Map).containsKey('mood'),
      isFalse,
    );
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('en móvil los diez ánimos no desbordan', (tester) async {
    await pumpApp(
      tester,
      completedUser(),
      loggedIn: true,
      size: const Size(360, 800),
    );

    expect(tester.takeException(), isNull);
    for (final (id, _, _) in _moods) {
      expect(find.byKey(Key('mood_chip_$id')), findsOneWidget);
    }
  });
}
