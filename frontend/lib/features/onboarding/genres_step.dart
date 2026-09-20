import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/inline_message.dart';
import '../../l10n/app_localizations.dart';
import '../me/me_controller.dart';
import '../movies/movie.dart';
import '../movies/movies_repository.dart';
import '../preferences/preferences.dart';
import '../preferences/preferences_repository.dart';
import 'onboarding_step_header.dart';

/// Paso 1: géneros que gustan, géneros a evitar y descripción libre opcional.
class GenresStep extends ConsumerStatefulWidget {
  const GenresStep({
    super.key,
    required this.onSaved,
    required this.onExplore,
    this.showExplore = true,
  });

  final VoidCallback onSaved;
  final VoidCallback onExplore;

  /// Al editar las preferencias desde Mi perfil no se ofrece "explorar".
  final bool showExplore;

  @override
  ConsumerState<GenresStep> createState() => _GenresStepState();
}

class _GenresStepState extends ConsumerState<GenresStep> {
  static const _maxDescription = 500;

  final _description = TextEditingController();
  final _favorite = <int>{};
  final _avoided = <int>{};
  bool _loaded = false;
  bool _loadFailed = false;
  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _loadSaved();
  }

  @override
  void dispose() {
    _description.dispose();
    super.dispose();
  }

  /// Precarga lo ya guardado: retomar el onboarding o volver desde el paso 2.
  Future<void> _loadSaved() async {
    setState(() {
      _loadFailed = false;
      _loaded = false;
    });
    try {
      final saved = await ref.read(preferencesRepositoryProvider).fetch();
      if (!mounted) return;
      setState(() {
        _favorite
          ..clear()
          ..addAll(saved.favoriteGenreIds);
        _avoided
          ..clear()
          ..addAll(saved.avoidedGenreIds);
        _description.text = saved.tasteDescription;
        _loaded = true;
      });
    } on ApiException {
      if (mounted) setState(() => _loadFailed = true);
    }
  }

  Future<void> _save() async {
    final l10n = AppLocalizations.of(context);
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await ref
          .read(preferencesRepositoryProvider)
          .save(
            Preferences(
              favoriteGenreIds: _favorite,
              avoidedGenreIds: _avoided,
              tasteDescription: _description.text.trim(),
            ),
          );
      await ref.read(meControllerProvider.notifier).refresh();
      ref.invalidate(preferencesProvider);
      if (mounted) widget.onSaved();
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(
        () => _error = e.isNetworkError
            ? l10n.errorNetwork
            : l10n.errorInvalidInput,
      );
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  void _toggle(Set<int> target, int id, bool selected) {
    setState(() {
      if (selected) {
        target.add(id);
      } else {
        target.remove(id);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final language = Localizations.localeOf(context).languageCode;
    final genres = ref.watch(genresProvider(language));

    if (_loadFailed || genres.hasError) {
      return _Message(
        text: l10n.genresLoadError,
        retryLabel: l10n.retryButton,
        onRetry: () {
          ref.invalidate(genresProvider(language));
          _loadSaved();
        },
      );
    }
    if (!_loaded || !genres.hasValue) {
      return const Center(child: CircularProgressIndicator());
    }

    return ListView(
      padding: const EdgeInsets.symmetric(
        horizontal: AppSpacing.lg,
        vertical: AppSpacing.xl,
      ),
      children: [
        const OnboardingStepHeader(step: 1),
        const SizedBox(height: AppSpacing.xl),
        AppCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _ChipsTitle(
                icon: Icons.thumb_up_alt_outlined,
                color: AppColors.accent,
                title: l10n.genresPreferredTitle,
              ),
              const SizedBox(height: AppSpacing.md),
              _GenreChips(
                genres: genres.requireValue,
                selected: _favorite,
                blocked: _avoided,
                keyPrefix: 'favorite_genre',
                onChanged: (id, selected) => _toggle(_favorite, id, selected),
              ),
              const SizedBox(height: AppSpacing.xl),
              const Divider(),
              const SizedBox(height: AppSpacing.xl),
              _ChipsTitle(
                icon: Icons.block_rounded,
                color: AppColors.accentDeep,
                title: l10n.genresAvoidedTitle,
              ),
              const SizedBox(height: AppSpacing.md),
              _GenreChips(
                avoid: true,
                genres: genres.requireValue,
                selected: _avoided,
                blocked: _favorite,
                keyPrefix: 'avoided_genre',
                onChanged: (id, selected) => _toggle(_avoided, id, selected),
              ),
            ],
          ),
        ),
        const SizedBox(height: AppSpacing.lg),
        AppCard(
          child: TextField(
            key: const Key('taste_description_field'),
            controller: _description,
            maxLength: _maxDescription,
            maxLines: 4,
            decoration: InputDecoration(
              labelText: l10n.genresDescriptionLabel,
              hintText: l10n.genresDescriptionHint,
              alignLabelWithHint: true,
            ),
          ),
        ),
        if (_error != null) ...[
          const SizedBox(height: AppSpacing.sm),
          InlineMessage(_error!, key: const Key('genres_error')),
        ],
        const SizedBox(height: AppSpacing.xl),
        FilledButton(
          key: const Key('save_preferences_button'),
          onPressed: _saving ? null : _save,
          child: _saving
              ? const SizedBox(
                  height: 20,
                  width: 20,
                  child: CircularProgressIndicator(
                    strokeWidth: 2,
                    color: AppColors.onAccent,
                  ),
                )
              : Text(l10n.saveAndContinue),
        ),
        if (widget.showExplore)
          TextButton(
            key: const Key('explore_button'),
            onPressed: widget.onExplore,
            child: Text(l10n.exploreForNow),
          ),
      ],
    );
  }
}

/// Título de una lista de géneros con un icono que anticipa su significado.
class _ChipsTitle extends StatelessWidget {
  const _ChipsTitle({
    required this.icon,
    required this.color,
    required this.title,
  });

  final IconData icon;
  final Color color;
  final String title;

  @override
  Widget build(BuildContext context) {
    return Row(
      children: [
        Icon(icon, size: 20, color: color),
        const SizedBox(width: AppSpacing.sm),
        Expanded(
          child: Text(title, style: Theme.of(context).textTheme.titleMedium),
        ),
      ],
    );
  }
}

/// Un género no puede ser a la vez preferido y a evitar: los que están en la
/// otra lista quedan deshabilitados (el backend también lo rechaza). Los
/// preferidos se marcan en naranja con una marca; los que se evitan, en naranja
/// tostado con un icono de prohibido, para no confundir una lista con la otra.
class _GenreChips extends StatelessWidget {
  const _GenreChips({
    required this.genres,
    required this.selected,
    required this.blocked,
    required this.keyPrefix,
    required this.onChanged,
    this.avoid = false,
  });

  final List<Genre> genres;
  final Set<int> selected;
  final Set<int> blocked;
  final String keyPrefix;
  final void Function(int id, bool selected) onChanged;
  final bool avoid;

  @override
  Widget build(BuildContext context) {
    final chips = Wrap(
      spacing: AppSpacing.sm,
      runSpacing: AppSpacing.sm,
      children: [
        for (final genre in genres)
          FilterChip(
            key: Key('${keyPrefix}_${genre.id}'),
            label: Text(genre.name),
            selected: selected.contains(genre.id),
            showCheckmark: !avoid,
            avatar: avoid && selected.contains(genre.id)
                ? const Icon(Icons.block_rounded, size: 16)
                : null,
            onSelected: blocked.contains(genre.id)
                ? null
                : (value) => onChanged(genre.id, value),
          ),
      ],
    );
    if (!avoid) return chips;

    final theme = Theme.of(context);
    return Theme(
      data: theme.copyWith(
        chipTheme: theme.chipTheme.copyWith(
          color: WidgetStateProperty.resolveWith(
            (states) => states.contains(WidgetState.selected)
                ? AppColors.accentDeep.withValues(alpha: 0.28)
                : states.contains(WidgetState.disabled)
                ? AppColors.surface
                : AppColors.background,
          ),
          side: WidgetStateBorderSide.resolveWith(
            (states) => states.contains(WidgetState.selected)
                ? const BorderSide(color: AppColors.accentDeep, width: 1.5)
                : const BorderSide(color: AppColors.border),
          ),
          iconTheme: const IconThemeData(color: AppColors.cream),
        ),
      ),
      child: chips,
    );
  }
}

class _Message extends StatelessWidget {
  const _Message({
    required this.text,
    required this.retryLabel,
    required this.onRetry,
  });

  final String text;
  final String retryLabel;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(text, key: const Key('genres_load_error')),
          const SizedBox(height: 12),
          FilledButton.tonal(onPressed: onRetry, child: Text(retryLabel)),
        ],
      ),
    );
  }
}
