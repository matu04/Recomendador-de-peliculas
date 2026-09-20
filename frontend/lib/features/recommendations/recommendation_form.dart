import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme/app_tokens.dart';
import '../../core/widgets/accent_button.dart';
import '../../core/widgets/app_card.dart';
import '../../core/widgets/inline_message.dart';
import '../../l10n/app_localizations.dart';
import 'recommendation.dart';
import 'recommendation_controller.dart';
import 'section_reveal.dart';

/// Formulario para pedir una recomendación. Todo es opcional: sin tocar nada se
/// pide una recomendación según los gustos guardados.
class RecommendationForm extends ConsumerStatefulWidget {
  const RecommendationForm({super.key});

  @override
  ConsumerState<RecommendationForm> createState() => _RecommendationFormState();
}

class _RecommendationFormState extends ConsumerState<RecommendationForm> {
  static const _maxNote = 300;
  // Estados de ánimo: la experiencia que se quiere tener al ver la película (no
  // géneros). Son los valores que valida el backend.
  static const _moods = [
    'happy',
    'sad',
    'romantic',
    'nostalgic',
    'relaxed',
    'adventurous',
    'reflective',
    'laugh',
    'thrill',
    'scare',
  ];

  final _note = TextEditingController();
  String? _mood;
  String? _duration;

  // Entre el toque y el inicio de la solicitud se desplaza la pantalla hacia el
  // bloque: mientras tanto el botón ya muestra la carga y no admite otro toque.
  bool _starting = false;

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  String _moodLabel(AppLocalizations l10n, String mood) => switch (mood) {
    'happy' => l10n.moodHappy,
    'sad' => l10n.moodSad,
    'romantic' => l10n.moodRomantic,
    'nostalgic' => l10n.moodNostalgic,
    'relaxed' => l10n.moodRelaxed,
    'adventurous' => l10n.moodAdventurous,
    'reflective' => l10n.moodReflective,
    'laugh' => l10n.moodLaugh,
    'thrill' => l10n.moodThrill,
    _ => l10n.moodScare,
  };

  Future<void> _submit() async {
    if (_starting) return;
    final locale = Localizations.localeOf(context).languageCode;
    final params = RecommendationParams(
      mood: _mood,
      duration: _duration,
      note: _note.text,
      locale: locale,
    );
    final controller = ref.read(recommendationControllerProvider.notifier);
    setState(() => _starting = true);
    await revealSection(context);
    if (!mounted) return;
    setState(() => _starting = false);
    await controller.submit(params);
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

    final moodPicker = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(l10n.recoMoodLabel, style: text.titleSmall),
        const SizedBox(height: AppSpacing.md),
        Wrap(
          spacing: AppSpacing.sm,
          // Las filas ya miden 48 de alto por el área táctil de cada chip: sin
          // separación extra los diez ánimos quedan compactos.
          runSpacing: 0,
          children: [
            for (final mood in _moods)
              ChoiceChip(
                key: Key('mood_chip_$mood'),
                label: Text(_moodLabel(l10n, mood)),
                selected: _mood == mood,
                showCheckmark: false,
                onSelected: (selected) =>
                    setState(() => _mood = selected ? mood : null),
              ),
          ],
        ),
      ],
    );

    final durationPicker = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(l10n.recoDurationLabel, style: text.titleSmall),
        const SizedBox(height: AppSpacing.md),
        SegmentedButton<String>(
          key: const Key('duration_selector'),
          // Ocupa todo el ancho: en móvil los tres segmentos se reparten igual.
          expandedInsets: EdgeInsets.zero,
          emptySelectionAllowed: true,
          showSelectedIcon: false,
          selected: {?_duration},
          onSelectionChanged: (selection) => setState(
            () => _duration = selection.isEmpty ? null : selection.first,
          ),
          segments: [
            ButtonSegment(
              value: 'short',
              label: _DurationLabel(l10n.durationShort, l10n.durationShortHint),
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
      ],
    );

    final noteField = TextField(
      key: const Key('reco_note_field'),
      controller: _note,
      maxLength: _maxNote,
      maxLines: 4,
      decoration: InputDecoration(
        labelText: l10n.recoNoteLabel,
        hintText: l10n.recoNoteHint,
        alignLabelWithHint: true,
      ),
    );

    return AppCard(
      key: const Key('recommendation_form'),
      elevated: true,
      highlight: true,
      padding: const EdgeInsets.all(AppSpacing.xl),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Container(
                padding: const EdgeInsets.all(AppSpacing.md),
                decoration: BoxDecoration(
                  color: AppColors.accent,
                  borderRadius: BorderRadius.circular(AppRadius.md),
                ),
                child: const Icon(
                  Icons.auto_awesome_rounded,
                  color: AppColors.onAccent,
                ),
              ),
              const SizedBox(width: AppSpacing.lg),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(l10n.recoTitle, style: text.headlineSmall),
                    const SizedBox(height: AppSpacing.xs),
                    Text(
                      l10n.recoSubtitle,
                      style: text.bodyMedium?.copyWith(
                        color: AppColors.textSecondary,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: AppSpacing.xl),
          // En escritorio: ánimo y duración a la izquierda, nota a la derecha.
          LayoutBuilder(
            builder: (context, constraints) {
              if (constraints.maxWidth < 640) {
                return Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    moodPicker,
                    const SizedBox(height: AppSpacing.xl),
                    durationPicker,
                    const SizedBox(height: AppSpacing.xl),
                    noteField,
                  ],
                );
              }
              return Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        moodPicker,
                        const SizedBox(height: AppSpacing.xl),
                        durationPicker,
                      ],
                    ),
                  ),
                  const SizedBox(width: AppSpacing.xxl),
                  Expanded(child: noteField),
                ],
              );
            },
          ),
          if (error != null) ...[
            const SizedBox(height: AppSpacing.md),
            InlineMessage(error, key: const Key('reco_error')),
          ],
          const SizedBox(height: AppSpacing.xl),
          LayoutBuilder(
            builder: (context, constraints) {
              final button = AccentButton(
                key: const Key('request_recommendation_button'),
                label: l10n.requestRecommendationButton,
                icon: Icons.auto_awesome_rounded,
                loading: flow.submitting || _starting,
                onPressed: _submit,
              );
              // En móvil el botón ocupa todo el ancho: es la acción principal.
              return constraints.maxWidth < 640
                  ? SizedBox(width: double.infinity, child: button)
                  : Align(alignment: Alignment.centerLeft, child: button);
            },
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
          textAlign: TextAlign.center,
          style: Theme.of(context).textTheme.bodySmall
              ?.copyWith(fontSize: 10.5),
        ),
      ],
    );
  }
}
