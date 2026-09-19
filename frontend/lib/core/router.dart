import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../features/auth/auth_controller.dart';
import '../features/auth/login_page.dart';
import '../features/auth/register_page.dart';
import '../features/home/home_page.dart';
import '../features/me/me_controller.dart';
import '../features/me/splash_page.dart';
import '../features/onboarding/onboarding_page.dart';
import '../features/profile/profile_page.dart';
import '../features/shell/app_shell.dart';

const _authPaths = {'/login', '/register'};

/// Rutas a las que se puede volver tras cargar el estado del usuario.
const _returnable = {'/home', '/profile'};

final routerProvider = Provider<GoRouter>((ref) {
  // El router no se recrea al cambiar la sesión (perdería la navegación):
  // se le avisa con un Listenable para que reevalúe el redirect.
  final sessionChanges = ValueNotifier<int>(0);
  ref.listen(authControllerProvider, (_, _) => sessionChanges.value++);
  ref.listen(meControllerProvider, (_, _) => sessionChanges.value++);
  ref.listen(onboardingSkippedProvider, (_, _) => sessionChanges.value++);
  ref.onDispose(sessionChanges.dispose);

  return GoRouter(
    initialLocation: '/home',
    refreshListenable: sessionChanges,
    redirect: (context, state) {
      final location = state.matchedLocation;
      if (ref.read(authControllerProvider) == null) {
        return _authPaths.contains(location) ? null : '/login';
      }

      // Con sesión, el destino depende del estado que calcula el backend. Mientras
      // se carga, se guarda la ruta pedida (por ejemplo al recargar en /profile)
      // para volver a ella.
      final me = ref.read(meControllerProvider).value;
      if (me == null) {
        if (location == '/splash') return null;
        final from = _returnable.contains(location) ? '?from=$location' : '';
        return '/splash$from';
      }

      // El onboarding se ofrece al entrar (tras iniciar sesión o recargar), no en
      // cualquier momento: quitar una favorita desde el perfil no debe expulsar
      // al usuario de la pantalla en la que está.
      final justEntered =
          location == '/splash' || _authPaths.contains(location);
      final skipped = ref.read(onboardingSkippedProvider);
      if (justEntered && !me.onboardingCompleted && !skipped) {
        return '/onboarding';
      }
      if (!justEntered) return null;
      final from = state.uri.queryParameters['from'];
      return _returnable.contains(from) ? from : '/home';
    },
    routes: [
      GoRoute(path: '/login', builder: (context, state) => const LoginPage()),
      GoRoute(
        path: '/register',
        builder: (context, state) => const RegisterPage(),
      ),
      GoRoute(path: '/splash', builder: (context, state) => const SplashPage()),
      GoRoute(
        path: '/onboarding',
        builder: (context, state) => OnboardingPage(
          editingPreferences:
              state.uri.queryParameters['edit'] == 'preferences',
        ),
      ),
      StatefulShellRoute.indexedStack(
        builder: (context, state, navigationShell) =>
            AppShell(navigationShell: navigationShell),
        branches: [
          StatefulShellBranch(
            routes: [
              GoRoute(
                path: '/home',
                builder: (context, state) => const HomePage(),
              ),
            ],
          ),
          StatefulShellBranch(
            routes: [
              GoRoute(
                path: '/profile',
                builder: (context, state) => const ProfilePage(),
              ),
            ],
          ),
        ],
      ),
    ],
  );
});
