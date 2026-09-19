import 'dart:ui';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../providers.dart';

/// Idioma elegido por el usuario (null = el del dispositivo). Se guarda solo
/// en el navegador o dispositivo: es un ajuste de interfaz, no un dato de cuenta.
class LocaleController extends Notifier<Locale?> {
  static const _key = 'settings.locale';

  @override
  Locale? build() {
    final code = ref.read(sharedPreferencesProvider).getString(_key);
    return code == null ? null : Locale(code);
  }

  Future<void> setLocale(Locale locale) async {
    state = locale;
    await ref
        .read(sharedPreferencesProvider)
        .setString(_key, locale.languageCode);
  }
}

final localeControllerProvider = NotifierProvider<LocaleController, Locale?>(
  LocaleController.new,
);
