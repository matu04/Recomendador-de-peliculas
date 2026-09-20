import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_api.dart';

FakeApi completedUser() => FakeApi(
  hasPreferences: true,
  favoriteIds: const [603, 27205, 157336, 155, 335984],
);

/// Comprueba que el logo cargó su recurso (no cayó al texto de respaldo).
Finder logoImage(String assetName) => find.byWidgetPredicate(
  (widget) =>
      widget is Image &&
      widget.image is AssetImage &&
      (widget.image as AssetImage).assetName == 'assets/brand/$assetName.png',
);

void main() {
  group('marca y navegación', () {
    testWidgets('el login muestra el logo principal', (tester) async {
      await pumpApp(tester, FakeApi());

      expect(find.byKey(const Key('auth_logo')), findsOneWidget);
      expect(logoImage('LogoPrincipal'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('escritorio: barra superior con logo horizontal y sin barra '
        'inferior', (tester) async {
      await pumpApp(
        tester,
        completedUser(),
        loggedIn: true,
        size: const Size(1280, 900),
      );

      expect(find.byKey(const Key('desktop_header')), findsOneWidget);
      expect(logoImage('LogoHorizontal'), findsOneWidget);
      expect(find.byType(NavigationBar), findsNothing);
      expect(find.text('Inicio'), findsOneWidget);
      expect(find.text('Mi perfil'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('móvil: encabezado con isotipo y barra inferior', (
      tester,
    ) async {
      await pumpApp(
        tester,
        completedUser(),
        loggedIn: true,
        size: const Size(390, 844),
      );

      expect(find.byKey(const Key('mobile_header')), findsOneWidget);
      expect(logoImage('Isotipo'), findsOneWidget);
      expect(logoImage('LogoHorizontal'), findsNothing);
      expect(find.byType(NavigationBar), findsOneWidget);
      expect(tester.takeException(), isNull);
    });
  });
}
