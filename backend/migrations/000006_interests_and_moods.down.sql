DROP TABLE movie_interests;

-- Los ánimos nuevos no existen en el esquema anterior: se pierden al volver atrás.
UPDATE recommendation_requests
   SET mood = ''
 WHERE mood NOT IN ('', 'fun', 'tense', 'emotional', 'thoughtful', 'relaxed', 'adventurous');

ALTER TABLE recommendation_requests
    DROP CONSTRAINT recommendation_requests_mood_valid;
ALTER TABLE recommendation_requests
    ADD CONSTRAINT recommendation_requests_mood_valid
        CHECK (mood IN ('', 'fun', 'tense', 'emotional', 'thoughtful', 'relaxed', 'adventurous'));
