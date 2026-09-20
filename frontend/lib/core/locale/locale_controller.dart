import 'dart:ui';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../providers.dart';

/// Idioma de la interfaz. Por defecto es español; si el usuario eligió otro se
/// respeta esa preferencia, que se guarda solo en el navegador o dispositivo (es
/// un ajuste de interfaz, no un dato de cuenta) y no se pisa al iniciar sesión.
class LocaleController extends Notifier<Locale> {
  static const _key = 'settings.locale';
  static const defaultLocale = Locale('es');
  static const _supported = {'es', 'en'};

  @override
  Locale build() {
    final code = ref.read(sharedPreferencesProvider).getString(_key);
    return code != null && _supported.contains(code)
        ? Locale(code)
        : defaultLocale;
  }

  Future<void> setLocale(Locale locale) async {
    state = locale;
    await ref
        .read(sharedPreferencesProvider)
        .setString(_key, locale.languageCode);
  }
}

final localeControllerProvider = NotifierProvider<LocaleController, Locale>(
  LocaleController.new,
);
