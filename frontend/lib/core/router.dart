import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../features/auth/auth_controller.dart';
import '../features/auth/login_page.dart';
import '../features/auth/register_page.dart';
import '../features/home/home_page.dart';
import '../features/profile/profile_page.dart';
import '../features/shell/app_shell.dart';

const _authPaths = {'/login', '/register'};

final routerProvider = Provider<GoRouter>((ref) {
  // El router no se recrea al cambiar la sesión (perdería la navegación):
  // se le avisa con un Listenable para que reevalúe el redirect.
  final sessionChanges = ValueNotifier<int>(0);
  ref.listen(authControllerProvider, (_, _) => sessionChanges.value++);
  ref.onDispose(sessionChanges.dispose);

  return GoRouter(
    initialLocation: '/home',
    refreshListenable: sessionChanges,
    redirect: (context, state) {
      final loggedIn = ref.read(authControllerProvider) != null;
      final onAuthPage = _authPaths.contains(state.matchedLocation);
      if (!loggedIn) return onAuthPage ? null : '/login';
      return onAuthPage ? '/home' : null;
    },
    routes: [
      GoRoute(path: '/login', builder: (context, state) => const LoginPage()),
      GoRoute(
        path: '/register',
        builder: (context, state) => const RegisterPage(),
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
