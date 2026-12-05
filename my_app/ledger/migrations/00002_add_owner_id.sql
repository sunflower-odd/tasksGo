-- +goose Up
ALTER TABLE budgets ADD COLUMN owner_id BIGINT NOT NULL DEFAULT 1 CHECK (owner_id > 0);
ALTER TABLE expenses ADD COLUMN owner_id BIGINT NOT NULL DEFAULT 1 CHECK (owner_id > 0);

ALTER TABLE budgets ALTER COLUMN owner_id DROP DEFAULT;
ALTER TABLE expenses ALTER COLUMN owner_id DROP DEFAULT;

ALTER TABLE budgets DROP CONSTRAINT budgets_category_key;
ALTER TABLE budgets ADD CONSTRAINT budgets_owner_id_category_key UNIQUE (owner_id, category);

DROP INDEX idx_expenses_category_date;
CREATE INDEX idx_expenses_owner_category ON expenses (owner_id, category);
CREATE INDEX idx_expenses_owner_date ON expenses (owner_id, date);

-- +goose Down
ALTER TABLE budgets ADD CONSTRAINT budgets_category_key UNIQUE (category);
ALTER TABLE budgets DROP CONSTRAINT budgets_owner_id_category_key;

DROP INDEX idx_expenses_owner_category;
DROP INDEX idx_expenses_owner_date;
CREATE INDEX idx_expenses_category_date ON expenses (category, date);

ALTER TABLE budgets DROP COLUMN owner_id;
ALTER TABLE expenses DROP COLUMN owner_id;
