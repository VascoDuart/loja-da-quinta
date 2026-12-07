-- Lets the readonly role read the sequences of the loja schema (#19).
--
-- The weekly backup (backup.yml, RNF-12) runs pg_dump as readonly, the least
-- privileged role. pg_dump reads every sequence it dumps (sale_number_seq, the
-- identity columns, goose's own table), and readonly only had SELECT on tables.
--
-- The roles only exist where infra/ created them (local compose, Neon). The
-- integration tests run migrations without them, so this does nothing there.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'readonly')
     AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'migrator') THEN
    EXECUTE 'GRANT SELECT ON ALL SEQUENCES IN SCHEMA loja TO readonly';
    EXECUTE 'ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA loja GRANT SELECT ON SEQUENCES TO readonly';
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'readonly')
     AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'migrator') THEN
    EXECUTE 'ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA loja REVOKE SELECT ON SEQUENCES FROM readonly';
    EXECUTE 'REVOKE SELECT ON ALL SEQUENCES IN SCHEMA loja FROM readonly';
  END IF;
END
$$;
-- +goose StatementEnd
