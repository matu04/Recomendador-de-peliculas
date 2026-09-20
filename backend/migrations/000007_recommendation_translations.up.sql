-- Traducciones de la explicación (reasoning) de una recomendación ya generada.
-- La explicación original queda intacta en recommendations.reasoning, en el idioma
-- de la solicitud (recommendation_requests.locale). Esta tabla guarda como mucho
-- una traducción por recomendación e idioma, así cambiar de idioma varias veces no
-- vuelve a llamar a Groq. Migración solo aditiva: no toca datos existentes.
--
-- status: PENDING (encolada o en curso), COMPLETED (con texto) o FAILED
-- (reintentos agotados; la API vuelve a intentarla pasado un tiempo).
CREATE TABLE recommendation_translations (
    recommendation_id UUID NOT NULL REFERENCES recommendations(id) ON DELETE CASCADE,
    language          TEXT NOT NULL CHECK (language IN ('es', 'en')),
    status            TEXT NOT NULL DEFAULT 'PENDING'
                      CHECK (status IN ('PENDING', 'COMPLETED', 'FAILED')),
    reasoning         TEXT CHECK (char_length(reasoning) <= 2000),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (recommendation_id, language),
    CONSTRAINT recommendation_translations_text_iff_completed
        CHECK ((status = 'COMPLETED') = (reasoning IS NOT NULL))
);
