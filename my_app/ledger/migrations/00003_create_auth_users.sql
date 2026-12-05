-- +goose Up
CREATE TABLE auth_users (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL
);

SELECT setval(
    pg_get_serial_sequence('auth_users', 'id'),
    GREATEST(1, (SELECT MAX(owner_id) FROM budgets), (SELECT MAX(owner_id) FROM expenses))
);

-- +goose Down
DROP TABLE auth_users;
