import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/accent_button.dart';
import '../../core/widgets/app_card.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation.dart';
import 'recommendation_controller.dart';

/// Formulario para pedir una recomendación. Todo es opcional: sin tocar nada se
/// pide una recomendación según los gustos guardados.
class RecommendationForm extends ConsumerStatefulWidget {
  const RecommendationForm({super.key});

  @override
  ConsumerState<RecommendationForm> createState() => _RecommendationFormState();
}

class _RecommendationFormState extends ConsumerState<RecommendationForm> {
  static const _maxNote = 300;
  static const _moods = [
    'fun',
    'tense',
    'emotional',
    'thoughtful',
    'relaxed',
    'adventurous',
  ];

  final _note = TextEditingController();
  String? _mood;
  String? _duration;

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  String _moodLabel(AppLocalizations l10n, String mood) => switch (mood) {
    'fun' => l10n.moodFun,
    'tense' => l10n.moodTense,
    'emotional' => l10n.moodEmotional,
    'thoughtful' => l10n.moodThoughtful,
    'relaxed' => l10n.moodRelaxed,
    _ => l10n.moodAdventurous,
  };

  void _submit() {
    final locale = Localizations.localeOf(context).languageCode;
    ref
        .read(recommendationControllerProvider.notifier)
        .submit(
          RecommendationParams(
            mood: _mood,
            duration: _duration,
            note: _note.text,
            locale: locale,
          ),
        );
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final text = Theme.of(context).textTheme;
    final flow = ref.watch(recommendationControllerProvider);
    final error = switch (flow.error) {
      null => null,
      RecommendationError.network => l10n.errorNetwork,
      RecommendationError.invalidInput => l10n.recoErrorInvalid,
      RecommendationError.notEnoughFavorites => l10n.recoErrorNotEnough,
      RecommendationError.generic => l10n.errorUnknown,
    };

    return AppCard(
      key: const Key('recommendation_form'),
      elevated: true,
      gradient: const LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: [Color(0xFF173149), Color(0xFF102437)],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.auto_awesome, color: AppColors.accent),
              const SizedBox(width: AppSpacing.sm),
              Expanded(child: Text(l10n.recoTitle, style: text.headlineSmall)),
            ],
          ),
          const SizedBox(height: AppSpacing.sm),
          Text(
            l10n.recoSubtitle,
            style: text.bodyMedium?.copyWith(color: AppColors.textSecondary),
          ),
          const SizedBox(height: AppSpacing.xl),
          Text(l10n.recoMoodLabel, style: text.titleSmall),
          const SizedBox(height: AppSpacing.sm),
          Wrap(
            spacing: AppSpacing.sm,
            runSpacing: AppSpacing.sm,
            children: [
              for (final mood in _moods)
                ChoiceChip(
                  key: Key('mood_chip_$mood'),
                  label: Text(_moodLabel(l10n, mood)),
                  selected: _mood == mood,
                  onSelected: (selected) =>
                      setState(() => _mood = selected ? mood : null),
                ),
            ],
          ),
          const SizedBox(height: AppSpacing.xl),
          Text(l10n.recoDurationLabel, style: text.titleSmall),
          const SizedBox(height: AppSpacing.sm),
          SegmentedButton<String>(
            key: const Key('duration_selector'),
            emptySelectionAllowed: true,
            showSelectedIcon: false,
            selected: {?_duration},
            onSelectionChanged: (selection) => setState(
              () => _duration = selection.isEmpty ? null : selection.first,
            ),
            segments: [
              ButtonSegment(
                value: 'short',
                label: _DurationLabel(
                  l10n.durationShort,
                  l10n.durationShortHint,
                ),
              ),
              ButtonSegment(
                value: 'medium',
                label: _DurationLabel(
                  l10n.durationMedium,
                  l10n.durationMediumHint,
                ),
              ),
              ButtonSegment(
                value: 'long',
                label: _DurationLabel(l10n.durationLong, l10n.durationLongHint),
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.xl),
          TextField(
            key: const Key('reco_note_field'),
            controller: _note,
            maxLength: _maxNote,
            maxLines: 3,
            decoration: InputDecoration(
              labelText: l10n.recoNoteLabel,
              hintText: l10n.recoNoteHint,
            ),
          ),
          if (error != null) ...[
            const SizedBox(height: AppSpacing.sm),
            Text(
              error,
              key: const Key('reco_error'),
              style: const TextStyle(color: AppColors.error),
            ),
          ],
          const SizedBox(height: AppSpacing.lg),
          Align(
            alignment: Alignment.centerLeft,
            child: AccentButton(
              key: const Key('request_recommendation_button'),
              label: l10n.requestRecommendationButton,
              icon: Icons.auto_awesome,
              loading: flow.submitting,
              onPressed: _submit,
            ),
          ),
        ],
      ),
    );
  }
}

class _DurationLabel extends StatelessWidget {
  const _DurationLabel(this.name, this.hint);

  final String name;
  final String hint;

  @override
  Widget build(BuildContext context) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(name),
        Text(
          hint,
          style: Theme.of(context).textTheme.bodySmall?.copyWith(fontSize: 11),
        ),
      ],
    );
  }
}
