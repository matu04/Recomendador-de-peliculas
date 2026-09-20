-- 1) Diez estados de ánimo. El CHECK sigue aceptando los seis valores anteriores
--    (fun, tense, emotional, thoughtful, relaxed, adventurous) para no invalidar
--    las solicitudes ya guardadas; la API solo acepta los diez nuevos.
ALTER TABLE recommendation_requests
    DROP CONSTRAINT recommendation_requests_mood_valid;
ALTER TABLE recommendation_requests
    ADD CONSTRAINT recommendation_requests_mood_valid
        CHECK (mood IN (
            '',
            'fun', 'tense', 'emotional', 'thoughtful',
            'happy', 'sad', 'romantic', 'nostalgic', 'relaxed', 'adventurous',
            'reflective', 'laugh', 'thrill', 'scare'
        ));

-- 2) "Me interesa" como colección propia del usuario: películas que quiere ver o
--    explorar. Es independiente de movie_likes (favoritas) y de movie_watches
--    (vistas): una película puede estar en varias y quitar una no toca las otras.
--    Guarda el mismo snapshot mínimo que las demás colecciones.
CREATE TABLE movie_interests (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tmdb_movie_id INTEGER NOT NULL,
    title         TEXT NOT NULL,
    poster_path   TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, tmdb_movie_id)
);

-- 3) Relleno inicial: el "Me interesa" que el usuario ya había dado a una
--    recomendación (su opinión vigente más reciente por película) pasa a la
--    colección. Solo inserta filas nuevas; no modifica ni borra el feedback.
INSERT INTO movie_interests (user_id, tmdb_movie_id, title, poster_path, created_at)
SELECT user_id, tmdb_movie_id, title, poster_path, decided_at
FROM (
    SELECT DISTINCT ON (r.user_id, rec.tmdb_movie_id)
           r.user_id, rec.tmdb_movie_id, rec.title, rec.poster_path,
           fb.is_positive, fb.updated_at AS decided_at
    FROM recommendation_feedback fb
    JOIN recommendations rec ON rec.id = fb.recommendation_id
    JOIN recommendation_requests r ON r.id = rec.request_id
    ORDER BY r.user_id, rec.tmdb_movie_id, fb.updated_at DESC, fb.id DESC
) latest
WHERE is_positive
ON CONFLICT (user_id, tmdb_movie_id) DO NOTHING;
