-- Identidad visible del usuario. Todo es opcional y aditivo: las filas
-- existentes quedan con NULL (nombre visible = username, sin foto).
--
-- La foto NO se guarda en PostgreSQL: los bytes viven en un volumen local y
-- aquí solo quedan sus metadatos (tipo y momento del último cambio, que sirve
-- para revalidar la caché del navegador).
ALTER TABLE users
    ADD COLUMN display_name        TEXT,
    ADD COLUMN avatar_content_type TEXT,
    ADD COLUMN avatar_updated_at   TIMESTAMPTZ,
    ADD CONSTRAINT users_display_name_length
        CHECK (display_name IS NULL OR char_length(display_name) BETWEEN 1 AND 40),
    ADD CONSTRAINT users_avatar_type_valid
        CHECK (avatar_content_type IS NULL OR avatar_content_type IN ('image/jpeg', 'image/png')),
    ADD CONSTRAINT users_avatar_consistent
        CHECK ((avatar_content_type IS NULL) = (avatar_updated_at IS NULL));
