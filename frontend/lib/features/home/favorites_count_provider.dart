import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';

/// Cantidad de favoritos del usuario. En F0 solo comprueba que la sesión y el
/// proxy funcionan contra un endpoint protegido que no consulta servicios externos.
final favoritesCountProvider = FutureProvider.autoDispose<int>((ref) async {
  final json = await ref.watch(apiClientProvider).get('/likes');
  return (json['likes'] as List<dynamic>).length;
});
