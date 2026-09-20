import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_tokens.dart';
import '../../l10n/app_localizations.dart';
import '../me/me_controller.dart';
import 'avatar_controller.dart';
import 'avatar_picker.dart';
import 'avatar_validation.dart';
import 'display_name_validation.dart';
import 'user_avatar.dart';

Future<void> showEditProfileDialog(BuildContext context) => showDialog<void>(
  context: context,
  builder: (_) => const EditProfileDialog(),
);

/// Edita cómo se ve el usuario: nombre visible y foto. La foto se guarda en el
/// momento de elegirla o quitarla; el nombre, al pulsar "Guardar".
class EditProfileDialog extends ConsumerStatefulWidget {
  const EditProfileDialog({super.key});

  @override
  ConsumerState<EditProfileDialog> createState() => _EditProfileDialogState();
}

class _EditProfileDialogState extends ConsumerState<EditProfileDialog> {
  late final TextEditingController _name;
  DisplayNameProblem? _nameProblem;
  String? _avatarError;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    final me = ref.read(meControllerProvider).value;
    // Solo se precarga un nombre elegido: si se usa el usuario como alternativa,
    // el campo queda vacío (y el usuario se ve como sugerencia).
    _name = TextEditingController(
      text: me != null && me.displayName != me.username ? me.displayName : '',
    );
  }

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  Future<void> _pickPhoto() async {
    final l10n = AppLocalizations.of(context);
    setState(() => _avatarError = null);
    final PickedImage? picked;
    try {
      picked = await ref.read(avatarPickerProvider).pick();
    } on AvatarPickTooLarge {
      setState(() => _avatarError = l10n.avatarTooLarge);
      return;
    } on Object {
      setState(() => _avatarError = l10n.avatarSaveError);
      return;
    }
    if (picked == null) return; // canceló

    final problem = checkAvatar(picked.bytes);
    if (problem != null) {
      setState(
        () => _avatarError = switch (problem) {
          AvatarProblem.tooLarge => l10n.avatarTooLarge,
          AvatarProblem.unsupportedType => l10n.avatarUnsupported,
        },
      );
      return;
    }
    await _runAvatarChange(
      () => ref.read(avatarControllerProvider.notifier).upload(picked!.bytes),
    );
  }

  Future<void> _removePhoto() => _runAvatarChange(
    () => ref.read(avatarControllerProvider.notifier).remove(),
  );

  Future<void> _runAvatarChange(Future<void> Function() change) async {
    final l10n = AppLocalizations.of(context);
    setState(() {
      _busy = true;
      _avatarError = null;
    });
    try {
      await change();
    } on ApiException catch (e) {
      // El backend repite la validación: si rechaza la foto, se explica por qué.
      if (mounted) {
        setState(
          () => _avatarError = switch (e.statusCode) {
            413 => l10n.avatarTooLarge,
            415 => l10n.avatarUnsupported,
            _ => l10n.avatarSaveError,
          },
        );
      }
    } on Object {
      if (mounted) setState(() => _avatarError = l10n.avatarSaveError);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _save() async {
    final l10n = AppLocalizations.of(context);
    final navigator = Navigator.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final problem = checkDisplayName(_name.text);
    setState(() => _nameProblem = problem);
    if (problem != null) return;

    setState(() => _busy = true);
    try {
      await ref
          .read(meControllerProvider.notifier)
          .updateDisplayName(normalizeDisplayName(_name.text));
      navigator.pop();
    } on Object {
      messenger.showSnackBar(SnackBar(content: Text(l10n.profileSaveError)));
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final me = ref.watch(meControllerProvider).value;
    final hasAvatar = me?.hasAvatar ?? false;

    return AlertDialog(
      key: const Key('edit_profile_dialog'),
      title: Text(l10n.profileEditTitle),
      content: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Center(
                child: UserAvatar(name: me?.displayName ?? '', radius: 44),
              ),
              const SizedBox(height: AppSpacing.md),
              Wrap(
                alignment: WrapAlignment.center,
                spacing: AppSpacing.sm,
                children: [
                  FilledButton.tonalIcon(
                    key: const Key('avatar_upload_button'),
                    onPressed: _busy ? null : _pickPhoto,
                    icon: const Icon(Icons.photo_camera_outlined),
                    label: Text(
                      hasAvatar ? l10n.avatarChange : l10n.avatarUpload,
                    ),
                  ),
                  if (hasAvatar)
                    TextButton.icon(
                      key: const Key('avatar_remove_button'),
                      onPressed: _busy ? null : _removePhoto,
                      icon: const Icon(Icons.delete_outline),
                      label: Text(l10n.avatarRemove),
                    ),
                ],
              ),
              const SizedBox(height: AppSpacing.xs),
              Center(
                child: Text(
                  _avatarError ?? l10n.avatarHelp,
                  key: Key(
                    _avatarError == null ? 'avatar_help' : 'avatar_error',
                  ),
                  textAlign: TextAlign.center,
                  style: text.bodySmall?.copyWith(
                    color: _avatarError == null
                        ? AppColors.textSecondary
                        : AppColors.error,
                  ),
                ),
              ),
              const SizedBox(height: AppSpacing.xl),
              TextField(
                key: const Key('display_name_field'),
                controller: _name,
                enabled: !_busy,
                maxLength: maxDisplayNameLength,
                decoration: InputDecoration(
                  labelText: l10n.displayNameLabel,
                  hintText: me?.username,
                  helperText: l10n.displayNameHelp,
                  errorText: switch (_nameProblem) {
                    null => null,
                    DisplayNameProblem.tooLong => l10n.displayNameTooLong(
                      maxDisplayNameLength,
                    ),
                    DisplayNameProblem.invalidCharacters =>
                      l10n.displayNameInvalid,
                  },
                ),
                onSubmitted: (_) => _busy ? null : _save(),
              ),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          key: const Key('edit_profile_cancel'),
          onPressed: _busy ? null : () => Navigator.of(context).pop(),
          child: Text(l10n.cancelButton),
        ),
        FilledButton(
          key: const Key('display_name_save_button'),
          onPressed: _busy ? null : _save,
          child: Text(l10n.saveButton),
        ),
      ],
    );
  }
}
