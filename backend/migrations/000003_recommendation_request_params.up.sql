-- Parámetros opcionales de cada solicitud de recomendación. El ánimo y la
-- duración son valores de una lista cerrada; solo la nota es texto libre (y
-- llega al prompt como dato no confiable). '' significa "sin preferencia".
ALTER TABLE recommendation_requests
    ADD COLUMN mood     TEXT NOT NULL DEFAULT '',
    ADD COLUMN duration TEXT NOT NULL DEFAULT '',
    ADD COLUMN note     TEXT NOT NULL DEFAULT '',
    ADD COLUMN locale   TEXT NOT NULL DEFAULT 'es',
    ADD CONSTRAINT recommendation_requests_mood_valid
        CHECK (mood IN ('', 'fun', 'tense', 'emotional', 'thoughtful', 'relaxed', 'adventurous')),
    ADD CONSTRAINT recommendation_requests_duration_valid
        CHECK (duration IN ('', 'short', 'medium', 'long')),
    ADD CONSTRAINT recommendation_requests_note_length
        CHECK (char_length(note) <= 300),
    ADD CONSTRAINT recommendation_requests_locale_valid
        CHECK (locale IN ('es', 'en'));
