import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/brand_logo.dart';
import '../../core/widgets/inline_message.dart';
import '../../l10n/app_localizations.dart';

/// Formulario compartido por login y registro: dos campos, validación local
/// con los mismos límites que el backend y traducción de los errores por status.
class AuthForm extends StatefulWidget {
  const AuthForm({
    super.key,
    required this.title,
    required this.submitLabel,
    required this.onSubmit,
    required this.switchLabel,
    required this.onSwitch,
  });

  final String title;
  final String submitLabel;
  final Future<void> Function(String username, String password) onSubmit;
  final String switchLabel;
  final VoidCallback onSwitch;

  @override
  State<AuthForm> createState() => _AuthFormState();
}

class _AuthFormState extends State<AuthForm> {
  final _formKey = GlobalKey<FormState>();
  final _username = TextEditingController();
  final _password = TextEditingController();
  bool _submitting = false;
  String? _error;

  @override
  void dispose() {
    _username.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_submitting || !_formKey.currentState!.validate()) return;
    final l10n = AppLocalizations.of(context);
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      await widget.onSubmit(_username.text.trim(), _password.text);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() => _error = _messageFor(e, l10n));
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  String _messageFor(ApiException e, AppLocalizations l10n) {
    if (e.isNetworkError) return l10n.errorNetwork;
    return switch (e.statusCode) {
      400 => l10n.errorInvalidInput,
      401 => l10n.errorInvalidCredentials,
      409 => l10n.errorUsernameTaken,
      _ => l10n.errorUnknown,
    };
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    // Con poca altura (móvil apaisado, teclado abierto) el logo se reduce para
    // que el formulario no quede fuera de la vista.
    final compact = MediaQuery.sizeOf(context).height < 700;
    return Scaffold(
      body: DecoratedBox(
        decoration: const BoxDecoration(
          gradient: RadialGradient(
            center: Alignment(0, -0.7),
            radius: 1.1,
            colors: [AppColors.surface, AppColors.background],
          ),
        ),
        child: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.symmetric(
                horizontal: AppSpacing.lg,
                vertical: AppSpacing.xl,
              ),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 440),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Center(
                      child: BrandLogo.principal(
                        key: const Key('auth_logo'),
                        height: compact
                            ? AppBrandSizes.principalAuthCompact
                            : AppBrandSizes.principalAuth,
                      ),
                    ),
                    const SizedBox(height: AppSpacing.xl),
                    AppCard(
                      elevated: true,
                      padding: const EdgeInsets.all(AppSpacing.xl),
                      child: AutofillGroup(
                        child: Form(
                          key: _formKey,
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: [
                              Text(widget.title, style: text.headlineSmall),
                              const SizedBox(height: AppSpacing.xl),
                              TextFormField(
                                key: const Key('username_field'),
                                controller: _username,
                                decoration: InputDecoration(
                                  labelText: l10n.usernameLabel,
                                  prefixIcon: const Icon(
                                    Icons.person_outline_rounded,
                                  ),
                                ),
                                autofillHints: const [AutofillHints.username],
                                textInputAction: TextInputAction.next,
                                validator: (value) {
                                  final length = (value ?? '').trim().length;
                                  return length < 3 || length > 32
                                      ? l10n.validationUsernameLength
                                      : null;
                                },
                              ),
                              const SizedBox(height: AppSpacing.lg),
                              TextFormField(
                                key: const Key('password_field'),
                                controller: _password,
                                decoration: InputDecoration(
                                  labelText: l10n.passwordLabel,
                                  prefixIcon: const Icon(
                                    Icons.lock_outline_rounded,
                                  ),
                                ),
                                obscureText: true,
                                autofillHints: const [AutofillHints.password],
                                onFieldSubmitted: (_) => _submit(),
                                validator: (value) {
                                  final length = (value ?? '').length;
                                  return length < 8 || length > 128
                                      ? l10n.validationPasswordLength
                                      : null;
                                },
                              ),
                              if (_error != null) ...[
                                const SizedBox(height: AppSpacing.lg),
                                InlineMessage(
                                  _error!,
                                  key: const Key('form_error'),
                                ),
                              ],
                              const SizedBox(height: AppSpacing.xl),
                              FilledButton(
                                key: const Key('submit_button'),
                                onPressed: _submitting ? null : _submit,
                                child: _submitting
                                    ? const SizedBox(
                                        height: 20,
                                        width: 20,
                                        child: CircularProgressIndicator(
                                          strokeWidth: 2,
                                          color: AppColors.onAccent,
                                        ),
                                      )
                                    : Text(widget.submitLabel),
                              ),
                              const SizedBox(height: AppSpacing.xs),
                              TextButton(
                                onPressed: widget.onSwitch,
                                child: Text(widget.switchLabel),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
