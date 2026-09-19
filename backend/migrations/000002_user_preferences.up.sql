-- Preferencias cinematográficas del usuario (onboarding). Son privadas: solo
-- el propio usuario las consulta y edita. Los géneros son IDs de TMDB.
CREATE TABLE user_preferences (
    user_id            UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    favorite_genre_ids INTEGER[] NOT NULL DEFAULT '{}',
    avoided_genre_ids  INTEGER[] NOT NULL DEFAULT '{}',
    taste_description  TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT user_preferences_genres_disjoint
        CHECK (NOT (favorite_genre_ids && avoided_genre_ids)),
    CONSTRAINT user_preferences_genres_limit
        CHECK (cardinality(favorite_genre_ids) <= 20 AND cardinality(avoided_genre_ids) <= 20),
    CONSTRAINT user_preferences_description_length
        CHECK (char_length(taste_description) <= 500)
);
