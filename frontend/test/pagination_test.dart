import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:movie_recommender/core/widgets/pagination_bar.dart';
import 'package:movie_recommender/l10n/app_localizations.dart';

void main() {
  group('paginationItems: ventana compacta con puntos suspensivos', () {
    test('pocas páginas: se listan todas', () {
      expect(paginationItems(1, 3), [1, 2, 3]);
      expect(paginationItems(2, 5, window: 1), [1, 2, 3, 4, 5]);
    });

    test('con muchas páginas no se muestran decenas de números', () {
      expect(paginationItems(1, 20), [1, 2, null, 20]);
      expect(paginationItems(6, 20), [1, null, 5, 6, 7, null, 20]);
      expect(paginationItems(20, 20), [1, null, 19, 20]);
      expect(paginationItems(4, 20), [1, 2, 3, 4, 5, null, 20]);
    });

    test('un solo número omitido se muestra en vez de "…"', () {
      expect(paginationItems(4, 8), [1, 2, 3, 4, 5, null, 8]);
      expect(paginationItems(5, 7), [1, null, 4, 5, 6, 7]);
    });

    test('sin páginas no hay nada que mostrar', () {
      expect(paginationItems(1, 0), isEmpty);
    });
  });

  group('pageCount y pageOf', () {
    test('cuenta páginas con el último grupo incompleto', () {
      expect(pageCount(0, 5), 0);
      expect(pageCount(5, 5), 1);
      expect(pageCount(6, 5), 2);
      expect(pageCount(15, 7), 3);
    });

    test('devuelve el tramo de cada página y no se sale de rango', () {
      final items = List.generate(12, (i) => i + 1);
      expect(pageOf(items, 1, 5), [1, 2, 3, 4, 5]);
      expect(pageOf(items, 3, 5), [11, 12]);
      // Una página que ya no existe (se quitaron elementos) usa la última.
      expect(pageOf(items, 9, 5), [11, 12]);
      expect(pageOf(<int>[], 1, 5), isEmpty);
    });
  });

  group('PaginationBar', () {
    Future<void> pumpBar(
      WidgetTester tester, {
      required int current,
      required int total,
      required ValueChanged<int> onChanged,
      Locale locale = const Locale('es'),
    }) => tester.pumpWidget(
      MaterialApp(
        locale: locale,
        supportedLocales: AppLocalizations.supportedLocales,
        localizationsDelegates: AppLocalizations.localizationsDelegates,
        home: Scaffold(
          body: PaginationBar(
            current: current,
            totalPages: total,
            onChanged: onChanged,
          ),
        ),
      ),
    );

    testWidgets('con una sola página no se muestra', (tester) async {
      await pumpBar(tester, current: 1, total: 1, onChanged: (_) {});
      expect(find.byKey(const Key('pagination_next')), findsNothing);
    });

    testWidgets('marca la página activa y navega con números y flechas', (
      tester,
    ) async {
      var current = 2;
      await pumpBar(
        tester,
        current: current,
        total: 5,
        onChanged: (p) => current = p,
      );

      // La activa no es pulsable; las demás sí.
      await tester.tap(find.byKey(const Key('pagination_page_2')));
      expect(current, 2);
      await tester.tap(find.byKey(const Key('pagination_page_4')));
      expect(current, 4);
      await tester.tap(find.byKey(const Key('pagination_next')));
      expect(current, 3);
      await tester.tap(find.byKey(const Key('pagination_prev')));
      expect(current, 1);
    });

    testWidgets(
      'en los extremos la flecha correspondiente está deshabilitada',
      (tester) async {
        var called = false;
        await pumpBar(
          tester,
          current: 1,
          total: 3,
          onChanged: (_) => called = true,
        );
        await tester.tap(find.byKey(const Key('pagination_prev')));
        expect(called, isFalse);

        await pumpBar(
          tester,
          current: 3,
          total: 3,
          onChanged: (_) => called = true,
        );
        await tester.tap(find.byKey(const Key('pagination_next')));
        expect(called, isFalse);
      },
    );

    testWidgets('cada botón mide lo suyo: no se estira al ancho disponible', (
      tester,
    ) async {
      await pumpBar(tester, current: 2, total: 5, onChanged: (_) {});
      for (final key in [
        'pagination_prev',
        'pagination_page_2',
        'pagination_next',
      ]) {
        final size = tester.getSize(find.byKey(Key(key)));
        expect(size.width, lessThan(60), reason: key);
        expect(size.height, lessThan(60), reason: key);
      }
      // Todos los números caben en una sola línea.
      final y1 = tester
          .getTopLeft(find.byKey(const Key('pagination_page_1')))
          .dy;
      final y5 = tester
          .getTopLeft(find.byKey(const Key('pagination_page_5')))
          .dy;
      expect(y1, y5);
    });

    testWidgets('con muchas páginas muestra puntos suspensivos', (
      tester,
    ) async {
      await pumpBar(tester, current: 10, total: 30, onChanged: (_) {});
      expect(find.text('…'), findsNWidgets(2));
      expect(find.byKey(const Key('pagination_page_10')), findsOneWidget);
      expect(find.byKey(const Key('pagination_page_15')), findsNothing);
    });

    testWidgets('los textos accesibles se traducen', (tester) async {
      await pumpBar(
        tester,
        current: 1,
        total: 3,
        onChanged: (_) {},
        locale: const Locale('en'),
      );
      expect(find.byTooltip('Next page'), findsOneWidget);
      expect(find.byTooltip('Page 2'), findsOneWidget);
    });
  });
}
