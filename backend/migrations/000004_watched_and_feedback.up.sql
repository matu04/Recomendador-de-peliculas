-- Películas vistas por el usuario, con puntuación opcional de 1 a 5.
-- Es independiente de movie_likes: una película puede estar en ambas listas y
-- quitar una no toca la otra. Quitar una película de vistas borra la fila y,
-- con ella, su puntuación.
CREATE TABLE movie_watches (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tmdb_movie_id INTEGER NOT NULL,
    title         TEXT NOT NULL,
    poster_path   TEXT,
    rating        SMALLINT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, tmdb_movie_id),
    CONSTRAINT movie_watches_rating_valid CHECK (rating IS NULL OR rating BETWEEN 1 AND 5)
);

-- Cuándo se registró o se cambió el feedback: si una misma película tiene
-- feedback en varias recomendaciones, prevalece el más reciente.
ALTER TABLE recommendation_feedback
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
