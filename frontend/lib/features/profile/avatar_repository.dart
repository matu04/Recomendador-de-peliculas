import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import 'avatar_validation.dart';

class AvatarRepository {
  AvatarRepository(this._api);

  final ApiClient _api;

  /// La foto del propio usuario, o null si no tiene (404).
  Future<Uint8List?> fetch() async {
    try {
      return await _api.getBytes('/me/avatar');
    } on ApiException catch (e) {
      if (e.statusCode == 404) return null;
      rethrow;
    }
  }

  /// Sube o reemplaza la foto. El tipo sale de los bytes, no de un nombre.
  Future<void> upload(Uint8List bytes) async {
    final contentType = detectAvatarContentType(bytes);
    if (contentType == null) throw const ApiException.invalidResponse();
    await _api.putBytes('/me/avatar', bytes, contentType: contentType);
  }

  Future<void> remove() => _api.delete('/me/avatar');
}

final avatarRepositoryProvider = Provider<AvatarRepository>(
  (ref) => AvatarRepository(ref.watch(apiClientProvider)),
);
