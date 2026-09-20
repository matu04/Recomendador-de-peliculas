ALTER TABLE users
    DROP CONSTRAINT users_avatar_consistent,
    DROP CONSTRAINT users_avatar_type_valid,
    DROP CONSTRAINT users_display_name_length,
    DROP COLUMN avatar_updated_at,
    DROP COLUMN avatar_content_type,
    DROP COLUMN display_name;
