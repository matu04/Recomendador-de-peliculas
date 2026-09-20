import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

Future<void> _pickFavorites(WidgetTester tester, List<int> ids) async {
  for (final id in ids) {
    await tester.tap(find.byKey(Key('movie_tile_$id')));
    await tester.pumpAndSettle();
  }
}

Future<void> _saveGenresStep(WidgetTester tester) async {
  await tester.ensureVisible(find.byKey(const Key('save_preferences_button')));
  await tester.tap(find.byKey(const Key('save_preferences_button')));
  await tester.pumpAndSettle();
}

/// Si el botón de continuar del paso de favoritas está habilitado.
bool _finishEnabled(WidgetTester tester) =>
    tester
        .widget<FilledButton>(find.byKey(const Key('finish_button')))
        .onPressed !=
    null;

void main() {
  testWidgets('un usuario nuevo empieza en el paso de géneros', (tester) async {
    await pumpApp(tester, FakeApi());
    await login(tester);

    expect(find.text('Cuéntanos tus gustos'), findsOneWidget);
    expect(find.text('Paso 1 de 2'), findsOneWidget);
    expect(find.text('Acción'), findsNWidgets(2)); // una vez por sección
  });

  testWidgets('los géneros se muestran en el idioma de la interfaz', (
    tester,
  ) async {
    await pumpApp(tester, FakeApi(), prefs: {'settings.locale': 'en'});
    await login(tester);

    expect(find.text('Action'), findsNWidgets(2));
    expect(find.text('Acción'), findsNothing);
  });

  testWidgets(
    'un género elegido como preferido queda bloqueado en "a evitar" y viceversa',
    (tester) async {
      await pumpApp(tester, FakeApi());
      await login(tester);

      await tester.tap(find.byKey(const Key('favorite_genre_28')));
      await tester.pumpAndSettle();
      expect(
        tester
            .widget<FilterChip>(find.byKey(const Key('avoided_genre_28')))
            .onSelected,
        isNull,
      );

      await tester.tap(
        find.byKey(const Key('favorite_genre_28')),
      ); // se desmarca
      await tester.pumpAndSettle();
      expect(
        tester
            .widget<FilterChip>(find.byKey(const Key('avoided_genre_28')))
            .onSelected,
        isNotNull,
      );
    },
  );

  testWidgets(
    'guardar los gustos envía lo elegido, persiste y pasa al paso de favoritas',
    (tester) async {
      final api = FakeApi();
      await pumpApp(tester, api);
      await login(tester);

      await tester.tap(find.byKey(const Key('favorite_genre_878')));
      await tester.tap(find.byKey(const Key('avoided_genre_27')));
      await tester.enterText(
        find.byKey(const Key('taste_description_field')),
        '  Ciencia ficción con giros  ',
      );
      await tester.pumpAndSettle();
      await _saveGenresStep(tester);

      expect(api.bodies['PUT /api/v1/me/preferences'], {
        'favorite_genre_ids': [878],
        'avoided_genre_ids': [27],
        'taste_description': 'Ciencia ficción con giros',
      });
      expect(api.hasPreferences, isTrue);
      expect(find.text('Paso 2 de 2'), findsOneWidget);
      expect(find.byKey(const Key('favorites_progress')), findsOneWidget);
    },
  );

  testWidgets('un error al guardar los gustos se muestra y no avanza', (
    tester,
  ) async {
    final api = FakeApi(failPreferences: true);
    await pumpApp(tester, api);
    await login(tester);

    await _saveGenresStep(tester);

    expect(find.byKey(const Key('genres_error')), findsOneWidget);
    expect(find.text('Paso 1 de 2'), findsOneWidget);
  });

  testWidgets('si los géneros no cargan se ofrece reintentar', (tester) async {
    final api = FakeApi(failGenres: true);
    await pumpApp(tester, api);
    await login(tester);

    expect(find.byKey(const Key('genres_load_error')), findsOneWidget);

    api.failGenres = false;
    await tester.tap(find.text('Reintentar'));
    await tester.pumpAndSettle();

    expect(find.text('Acción'), findsNWidgets(2));
  });

  testWidgets(
    'retomar: con gustos ya guardados arranca en favoritas con el contador real',
    (tester) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205, 157336],
      );
      await pumpApp(tester, api);
      await login(tester);

      expect(find.text('Paso 2 de 2'), findsOneWidget);
      expect(find.text('3 de 5 favoritas'), findsOneWidget);
      expect(
        find.text('Te faltan 2 películas para poder pedir recomendaciones.'),
        findsOneWidget,
      );
      expect(find.byKey(const Key('favorite_chip_603')), findsOneWidget);
    },
  );

  testWidgets(
    'retomar: al volver al paso 1 se precargan los gustos guardados',
    (tester) async {
      final api = FakeApi(
        hasPreferences: true,
        preferences: {
          'favorite_genre_ids': [878],
          'avoided_genre_ids': [27],
          'taste_description': 'Me gusta pensar',
        },
      );
      await pumpApp(tester, api);
      await login(tester);

      await tester.tap(find.byKey(const Key('back_button')));
      await tester.pumpAndSettle();

      expect(
        tester
            .widget<FilterChip>(find.byKey(const Key('favorite_genre_878')))
            .selected,
        isTrue,
      );
      expect(
        tester
            .widget<FilterChip>(find.byKey(const Key('avoided_genre_27')))
            .selected,
        isTrue,
      );
      expect(find.text('Me gusta pensar'), findsOneWidget);
    },
  );

  // Escritorio: antes ~160 px, ahora ~219. Móvil ya usa 2 columnas (el mínimo de
  // la grilla), así que el piso es el ancho de media pantalla.
  for (final (name, size, minWidth) in [
    ('escritorio', const Size(1280, 2400), 200.0),
    ('móvil', const Size(390, 2400), 170.0),
  ]) {
    testWidgets('los pósters seleccionables son grandes en $name', (
      tester,
    ) async {
      await pumpApp(tester, FakeApi(hasPreferences: true), size: size);
      await login(tester);

      final tile = tester.getSize(find.byKey(const Key('movie_tile_603')));
      expect(tile.width, greaterThanOrEqualTo(minWidth));
      expect(tester.takeException(), isNull);
    });
  }

  group('paso de favoritas: diseño', () {
    /// 20 populares falsas (ids 9001..9020) para superar el tope de 12.
    FakeApi twentyPopular() => FakeApi(hasPreferences: true)
      ..popularCatalog = [
        for (var i = 1; i <= 20; i++) (9000 + i, 'Popular $i', '2020-01-01'),
      ];

    final tiles = find.byWidgetPredicate(
      (w) => w.key.toString().startsWith("[<'movie_tile_"),
    );

    testWidgets('escritorio: 12 populares en tres filas de cuatro', (
      tester,
    ) async {
      await pumpApp(tester, twentyPopular(), size: const Size(1280, 2400));
      await login(tester);

      expect(tiles, findsNWidgets(12));
      expect(find.byKey(const Key('movie_tile_9012')), findsOneWidget);
      expect(find.byKey(const Key('movie_tile_9013')), findsNothing);

      final tops = <double>[];
      final lefts = <double>[];
      for (var id = 9001; id <= 9012; id++) {
        final rect = tester.getRect(find.byKey(Key('movie_tile_$id')));
        tops.add(rect.top);
        lefts.add(rect.left);
      }
      // Tres filas de cuatro: 3 alturas distintas, 4 posiciones horizontales.
      expect(tops.toSet().length, 3);
      expect(lefts.toSet().length, 4);
      expect(tops.where((t) => t == tops.first).length, 4);
      // Los cuatro pósters de una fila miden lo mismo y no se salen del ancho.
      final first = tester.getRect(find.byKey(const Key('movie_tile_9001')));
      final last = tester.getRect(find.byKey(const Key('movie_tile_9004')));
      expect(last.right, lessThanOrEqualTo(1280));
      expect(first.width, greaterThanOrEqualTo(200));
      expect(tester.takeException(), isNull);
    });

    testWidgets('sin más populares que cargar al desplazarse', (tester) async {
      final api = twentyPopular();
      await pumpApp(tester, api, size: const Size(1280, 900));
      await login(tester);

      await tester.drag(find.byType(Scrollable).first, const Offset(0, -3000));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('movie_tile_9013')), findsNothing);
      expect(api.count('GET /api/v1/movies/popular'), 1);
    });

    testWidgets('la búsqueda no tiene el tope de 12 y permite elegir', (
      tester,
    ) async {
      final api = twentyPopular();
      await pumpApp(tester, api, size: const Size(1280, 6000));
      await login(tester);

      await tester.enterText(
        find.byKey(const Key('movie_search_field')),
        'popular',
      );
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(tiles, findsNWidgets(20));

      // Una que no estaba entre las 12 populares se puede elegir y quitar.
      await tester.tap(find.byKey(const Key('movie_tile_9018')));
      await tester.pumpAndSettle();
      expect(api.likes.map((l) => l['tmdb_movie_id']), contains(9018));
      expect(find.byKey(const Key('favorite_chip_9018')), findsOneWidget);
      expect(find.text('1 de 5 favoritas'), findsOneWidget);

      await tester.tap(find.byKey(const Key('movie_tile_9018')));
      await tester.pumpAndSettle();
      expect(api.likes, isEmpty);
      expect(find.byKey(const Key('favorite_chip_9018')), findsNothing);
    });

    testWidgets('Inicio conserva su grilla: 18 populares, no las 12 del paso', (
      tester,
    ) async {
      final api =
          FakeApi(
              hasPreferences: true,
              favoriteIds: const [603, 27205, 155, 335984, 329865],
            )
            ..popularCatalog = [
              for (var i = 1; i <= 25; i++)
                (9000 + i, 'Popular $i', '2020-01-01'),
            ];
      await pumpApp(tester, api, loggedIn: true, size: const Size(1280, 6000));
      expect(tiles, findsNWidgets(18));
    });

    for (final (name, size, minWidth) in [
      ('escritorio', const Size(1280, 2400), 70.0),
      ('móvil', const Size(390, 2400), 56.0),
    ]) {
      testWidgets('los cinco espacios superiores son grandes en $name', (
        tester,
      ) async {
        await pumpApp(tester, FakeApi(hasPreferences: true), size: size);
        await login(tester);

        // Antes medían 38 px de ancho.
        final slots = [
          for (var n = 1; n <= 5; n++)
            tester.getRect(find.byKey(Key('favorite_slot_$n'))),
        ];
        for (final slot in slots) {
          expect(slot.width, greaterThanOrEqualTo(minWidth));
          expect(slot.height, closeTo(slot.width * 1.5, 0.5));
          expect(slot.right, lessThanOrEqualTo(size.width));
        }
        // Los cinco en una sola fila, sin superponerse.
        expect(slots.map((r) => r.top).toSet().length, 1);
        for (var i = 1; i < slots.length; i++) {
          expect(slots[i].left, greaterThanOrEqualTo(slots[i - 1].right));
        }

        // El contador y el botón siguen en la barra, sin desbordes.
        expect(find.byKey(const Key('favorites_progress')), findsOneWidget);
        expect(find.byKey(const Key('finish_button')), findsOneWidget);
        expect(tester.takeException(), isNull);
      });
    }

    testWidgets('elegidas ocupan los espacios; más de cinco no tienen tope', (
      tester,
    ) async {
      final api = FakeApi(hasPreferences: true);
      await pumpApp(tester, api, size: const Size(390, 2400));
      await login(tester);
      expect(_finishEnabled(tester), isFalse);

      await _pickFavorites(tester, [603, 27205, 157336, 155]);
      expect(_finishEnabled(tester), isFalse);
      // La elegida ocupa su espacio con el mismo tamaño que uno vacío.
      final chip = tester.getSize(find.byKey(const Key('favorite_chip_603')));
      final empty = tester.getSize(find.byKey(const Key('favorite_slot_5')));
      expect(chip.width, empty.width);

      await _pickFavorites(tester, [335984]);
      expect(_finishEnabled(tester), isTrue);
      await _pickFavorites(tester, [329865, 264660]);
      expect(find.text('7 favoritas'), findsOneWidget);
      expect(_finishEnabled(tester), isTrue);

      // Quitar hasta bajar de cinco vuelve a bloquear "Continuar".
      await tester.tap(find.byKey(const Key('movie_tile_264660')));
      await tester.tap(find.byKey(const Key('movie_tile_329865')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('movie_tile_155')));
      await tester.pumpAndSettle();
      expect(_finishEnabled(tester), isFalse);
      expect(tester.takeException(), isNull);
    });
  });

  testWidgets(
    'las populares se muestran sin buscar y la búsqueda filtra el catálogo',
    (tester) async {
      final api = FakeApi(hasPreferences: true);
      await pumpApp(tester, api);
      await login(tester);

      expect(find.text('Populares ahora'), findsOneWidget);
      expect(api.count('GET /api/v1/movies/popular'), 1);
      expect(find.byKey(const Key('movie_tile_603')), findsOneWidget);

      await tester.enterText(
        find.byKey(const Key('movie_search_field')),
        'dune',
      );
      await tester.pump(const Duration(milliseconds: 500)); // debounce
      await tester.pumpAndSettle();

      expect(api.count('GET /api/v1/movies/search'), 1);
      expect(find.byKey(const Key('movie_tile_438631')), findsOneWidget);
      expect(find.byKey(const Key('movie_tile_603')), findsNothing);
    },
  );

  testWidgets('escribir rápido hace una sola búsqueda (debounce)', (
    tester,
  ) async {
    final api = FakeApi(hasPreferences: true);
    await pumpApp(tester, api);
    await login(tester);

    for (final text in ['d', 'du', 'dun', 'dune']) {
      await tester.enterText(find.byKey(const Key('movie_search_field')), text);
      await tester.pump(const Duration(milliseconds: 100));
    }
    await tester.pump(const Duration(milliseconds: 500));
    await tester.pumpAndSettle();

    expect(api.count('GET /api/v1/movies/search'), 1);
  });

  testWidgets(
    'una búsqueda sin resultados y un error del catálogo se informan',
    (tester) async {
      final api = FakeApi(hasPreferences: true);
      await pumpApp(tester, api);
      await login(tester);

      await tester.enterText(
        find.byKey(const Key('movie_search_field')),
        'zzzz',
      );
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('search_empty')), findsOneWidget);

      api.failSearch = true;
      await tester.enterText(
        find.byKey(const Key('movie_search_field')),
        'matrix',
      );
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('search_error')), findsOneWidget);
    },
  );

  testWidgets(
    'elegir cinco favoritas: el contador sube, se guarda cada una y habilita continuar',
    (tester) async {
      final api = FakeApi(hasPreferences: true);
      await pumpApp(tester, api);
      await login(tester);
      expect(find.text('0 de 5 favoritas'), findsOneWidget);
      // La acción de continuar está a la vista desde el inicio, pero deshabilitada.
      expect(_finishEnabled(tester), isFalse);

      await _pickFavorites(tester, [603, 27205, 157336, 155]);
      expect(find.text('4 de 5 favoritas'), findsOneWidget);
      expect(_finishEnabled(tester), isFalse);
      expect(api.bodies['PUT /api/v1/likes/603'], {
        'title': 'The Matrix',
        'poster_path': null,
      });

      await _pickFavorites(tester, [335984]);
      // Con el mínimo cumplido no hay tope: se muestra el total.
      expect(find.text('5 favoritas'), findsOneWidget);
      expect(
        find.text('¡Listo! Ya puedes pedir recomendaciones.'),
        findsOneWidget,
      );
      expect(api.likes.length, 5);
      expect(_finishEnabled(tester), isTrue);
    },
  );

  testWidgets(
    'desmarcar desde la lista o desde el chip borra la favorita en el backend',
    (tester) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205],
      );
      await pumpApp(tester, api);
      await login(tester);

      await tester.tap(
        find.byKey(const Key('movie_tile_603')),
      ); // ya es favorita: la quita
      await tester.pumpAndSettle();

      expect(api.calls, contains('DELETE /api/v1/likes/603'));
      expect(find.text('1 de 5 favoritas'), findsOneWidget);
      expect(find.byKey(const Key('favorite_chip_603')), findsNothing);
    },
  );

  testWidgets(
    'un fallo al guardar una favorita avisa y no cambia el contador',
    (tester) async {
      final api = FakeApi(hasPreferences: true, failLikes: true);
      await pumpApp(tester, api);
      await login(tester);

      await tester.tap(find.byKey(const Key('movie_tile_603')));
      await tester.pumpAndSettle();

      expect(
        find.text('No se pudo guardar el cambio. Inténtalo de nuevo.'),
        findsOneWidget,
      );
      expect(find.text('0 de 5 favoritas'), findsOneWidget);
    },
  );

  testWidgets(
    'completar el onboarding y continuar lleva a Inicio con las recomendaciones habilitadas',
    (tester) async {
      final api = FakeApi(hasPreferences: true);
      await pumpApp(tester, api);
      await login(tester);

      await _pickFavorites(tester, [603, 27205, 157336, 155, 335984]);
      await tester.ensureVisible(find.byKey(const Key('finish_button')));
      await tester.tap(find.byKey(const Key('finish_button')));
      await tester.pumpAndSettle();

      expect(find.text('Hola, mateo'), findsOneWidget);
      expect(find.text('Pídenos una recomendación'), findsOneWidget);
      expect(find.byKey(const Key('onboarding_banner')), findsNothing);
    },
  );

  testWidgets(
    'explorar antes de completar: Inicio muestra el aviso y bloquea las recomendaciones',
    (tester) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205],
      );
      await pumpApp(tester, api);
      await login(tester);

      await tester.ensureVisible(find.byKey(const Key('explore_button')));
      await tester.tap(find.byKey(const Key('explore_button')));
      await tester.pumpAndSettle();

      expect(find.text('Hola, mateo'), findsOneWidget);
      expect(find.byKey(const Key('onboarding_banner')), findsOneWidget);
      expect(find.text('Recomendaciones bloqueadas'), findsOneWidget);
      expect(
        find.text('Te faltan 3 películas para poder pedir recomendaciones.'),
        findsOneWidget,
      );
      expect(
        find.byKey(const Key('request_recommendation_button')),
        findsNothing,
      );

      // Se puede seguir explorando: Mi perfil es accesible y no vuelve al onboarding.
      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('profile_header')), findsOneWidget);

      // Y desde Inicio se retoma el onboarding.
      await tester.tap(find.text('Inicio').first);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('resume_onboarding_button')));
      await tester.pumpAndSettle();
      expect(find.text('Paso 2 de 2'), findsOneWidget);
      expect(find.text('2 de 5 favoritas'), findsOneWidget);
    },
  );

  testWidgets(
    'cerrar sesión y volver a entrar retoma el onboarding (explorar no se recuerda)',
    (tester) async {
      final api = FakeApi(hasPreferences: true, favoriteIds: const [603]);
      await pumpApp(tester, api);
      await login(tester);
      await tester.ensureVisible(find.byKey(const Key('explore_button')));
      await tester.tap(find.byKey(const Key('explore_button')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Mi perfil').first);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('profile_settings_button')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('logout_button')));
      await tester.pumpAndSettle();

      await login(tester);

      expect(find.text('Paso 2 de 2'), findsOneWidget);
      expect(find.text('1 de 5 favoritas'), findsOneWidget);
    },
  );

  testWidgets(
    'con las cinco favoritas y los gustos, al iniciar sesión no se pasa por el onboarding',
    (tester) async {
      final api = FakeApi(
        hasPreferences: true,
        favoriteIds: const [603, 27205, 157336, 155, 335984],
      );
      await pumpApp(tester, api);
      await login(tester);

      expect(find.text('Cuéntanos tus gustos'), findsNothing);
      expect(find.text('Pídenos una recomendación'), findsOneWidget);
      expect(api.calls, isNot(contains('GET /api/v1/movies/genres')));
    },
  );
}
