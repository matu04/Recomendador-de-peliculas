import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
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
    return Scaffold(
      body: DecoratedBox(
        decoration: const BoxDecoration(
          gradient: RadialGradient(
            center: Alignment(0, -0.6),
            radius: 1.2,
            colors: [Color(0xFF12304A), AppColors.background],
          ),
        ),
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(AppSpacing.xl),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Row(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: [
                      const Icon(
                        Icons.movie_filter_rounded,
                        color: AppColors.primary,
                        size: 30,
                      ),
                      const SizedBox(width: AppSpacing.sm),
                      Text(
                        l10n.appBrand,
                        style: text.titleLarge?.copyWith(
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: AppSpacing.xl),
                  AppCard(
                    elevated: true,
                    padding: const EdgeInsets.all(AppSpacing.xxl),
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
                              Text(
                                _error!,
                                key: const Key('form_error'),
                                style: const TextStyle(color: AppColors.error),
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
                                        color: Colors.white,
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
    );
  }
}
