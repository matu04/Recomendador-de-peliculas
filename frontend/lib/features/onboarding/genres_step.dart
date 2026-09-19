import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_tokens.dart';
import '../../core/widgets/app_card.dart';
import '../../l10n/app_localizations.dart';
import '../me/me_controller.dart';
import '../movies/movie.dart';
import '../movies/movies_repository.dart';
import '../preferences/preferences.dart';
import '../preferences/preferences_repository.dart';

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

    final text = Theme.of(context).textTheme;
    return ListView(
      padding: const EdgeInsets.all(AppSpacing.xl),
      children: [
        Text(
          l10n.onboardingStepLabel(1, 2),
          style: text.labelLarge?.copyWith(color: AppColors.primary),
        ),
        const SizedBox(height: AppSpacing.lg),
        AppCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(l10n.genresPreferredTitle, style: text.titleMedium),
              const SizedBox(height: AppSpacing.md),
              _GenreChips(
                genres: genres.requireValue,
                selected: _favorite,
                blocked: _avoided,
                keyPrefix: 'favorite_genre',
                onChanged: (id, selected) => _toggle(_favorite, id, selected),
              ),
              const SizedBox(height: AppSpacing.xl),
              Text(l10n.genresAvoidedTitle, style: text.titleMedium),
              const SizedBox(height: AppSpacing.md),
              _GenreChips(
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
            ),
          ),
        ),
        if (_error != null) ...[
          const SizedBox(height: AppSpacing.sm),
          Text(
            _error!,
            key: const Key('genres_error'),
            style: const TextStyle(color: AppColors.error),
          ),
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
                    color: Colors.white,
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

/// Un género no puede ser a la vez preferido y a evitar: los que están en la
/// otra lista quedan deshabilitados (el backend también lo rechaza).
class _GenreChips extends StatelessWidget {
  const _GenreChips({
    required this.genres,
    required this.selected,
    required this.blocked,
    required this.keyPrefix,
    required this.onChanged,
  });

  final List<Genre> genres;
  final Set<int> selected;
  final Set<int> blocked;
  final String keyPrefix;
  final void Function(int id, bool selected) onChanged;

  @override
  Widget build(BuildContext context) {
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        for (final genre in genres)
          FilterChip(
            key: Key('${keyPrefix}_${genre.id}'),
            label: Text(genre.name),
            selected: selected.contains(genre.id),
            onSelected: blocked.contains(genre.id)
                ? null
                : (value) => onChanged(genre.id, value),
          ),
      ],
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
