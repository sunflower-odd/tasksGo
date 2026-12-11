-- +goose Up
CREATE TABLE report_versions (
    owner_id BIGINT PRIMARY KEY,
    version  BIGINT NOT NULL
);

-- +goose StatementBegin
CREATE FUNCTION bump_report_version() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    old_owner BIGINT;
    new_owner BIGINT;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        old_owner := OLD.owner_id;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        new_owner := NEW.owner_id;
    END IF;

    INSERT INTO report_versions (owner_id, version)
    SELECT DISTINCT owner_id, 1
    FROM (VALUES (old_owner), (new_owner)) AS affected(owner_id)
    WHERE owner_id IS NOT NULL
    ORDER BY owner_id
    ON CONFLICT (owner_id) DO UPDATE SET version = report_versions.version + 1;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER expenses_report_version
AFTER INSERT OR UPDATE OR DELETE ON expenses
FOR EACH ROW EXECUTE FUNCTION bump_report_version();

CREATE TRIGGER budgets_report_version
AFTER INSERT OR UPDATE OR DELETE ON budgets
FOR EACH ROW EXECUTE FUNCTION bump_report_version();

-- +goose Down
DROP TRIGGER budgets_report_version ON budgets;
DROP TRIGGER expenses_report_version ON expenses;
DROP FUNCTION bump_report_version();
DROP TABLE report_versions;
