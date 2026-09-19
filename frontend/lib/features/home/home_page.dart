import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../l10n/app_localizations.dart';
import '../auth/auth_controller.dart';
import 'favorites_count_provider.dart';

class HomePage extends ConsumerWidget {
  const HomePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final username = ref.watch(authControllerProvider)?.username ?? '';
    final favorites = ref.watch(favoritesCountProvider);

    return SafeArea(
      child: ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Text(
            l10n.homeGreeting(username),
            style: Theme.of(context).textTheme.headlineMedium,
          ),
          const SizedBox(height: 8),
          Text(l10n.homeSessionActive),
          const SizedBox(height: 16),
          favorites.when(
            data: (count) => Text(
              l10n.homeFavoritesCount(count),
              key: const Key('favorites_count'),
            ),
            loading: () => const LinearProgressIndicator(),
            error: (_, _) => Text(l10n.errorUnknown),
          ),
        ],
      ),
    );
  }
}
