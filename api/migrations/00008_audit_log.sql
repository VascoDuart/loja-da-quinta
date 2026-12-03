-- Registo de auditoria (#18, RF-16, RF-17, RNF-13, ADR-0017).
--
-- Cada alteração de dados e cada início de sessão deixa aqui uma linha, gravada
-- na mesma transação da alteração: nunca há alteração sem registo nem registo
-- sem alteração. O autor é nulo num login falhado e nas contas criadas pela
-- linha de comandos (createuser).

-- +goose Up
CREATE TABLE audit_log (
  id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  -- RESTRICT: um utilizador com histórico nunca se apaga (desativa-se).
  actor_id   uuid        REFERENCES users (id) ON DELETE RESTRICT,
  action     text        NOT NULL CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
  entity     text        NOT NULL CHECK (entity ~ '^[a-z_]+$'),
  entity_id  text        CHECK (entity_id IS NULL OR length(entity_id) BETWEEN 1 AND 100),
  -- Apagado ao fim de 90 dias (RNF-13), pela função audit_clear_old_ips.
  ip         inet,
  metadata   jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object')
);

-- A lista (mais recentes primeiro) e os filtros do GET /audit.
CREATE INDEX audit_log_created_idx ON audit_log (created_at DESC, id DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, created_at DESC);
CREATE INDEX audit_log_entity_idx ON audit_log (entity, entity_id, created_at DESC);
-- O job dos 90 dias só procura as linhas que ainda têm IP.
CREATE INDEX audit_log_ip_idx ON audit_log (created_at) WHERE ip IS NOT NULL;

-- Só de acrescento, para toda a gente (incluindo o dono das tabelas). A única
-- alteração aceite é a do RNF-13: tirar o IP de uma linha com mais de 90 dias,
-- sem mexer em mais nada.
-- +goose StatementBegin
CREATE FUNCTION audit_log_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE'
     AND OLD.ip IS NOT NULL AND NEW.ip IS NULL
     AND OLD.created_at < now() - interval '90 days'
     AND (NEW.id, NEW.created_at, NEW.actor_id, NEW.action, NEW.entity, NEW.entity_id, NEW.metadata)
         IS NOT DISTINCT FROM
         (OLD.id, OLD.created_at, OLD.actor_id, OLD.action, OLD.entity, OLD.entity_id, OLD.metadata)
  THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'audit_log só aceita INSERT (% recusado)', TG_OP
    USING ERRCODE = 'insufficient_privilege';
END $$;
-- +goose StatementEnd

CREATE TRIGGER audit_log_no_update_delete
  BEFORE UPDATE OR DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION audit_log_append_only();

CREATE TRIGGER audit_log_no_truncate
  BEFORE TRUNCATE ON audit_log
  FOR EACH STATEMENT EXECUTE FUNCTION audit_log_append_only();

-- O job dos 90 dias (ADR-0017). Corre com os privilégios do dono (o migrator),
-- porque o papel app não tem UPDATE na tabela. É estreita de propósito: não
-- tem argumentos (o app não pode encurtar o prazo) e só anula o IP; o trigger
-- recusaria qualquer outra coisa. O search_path fica fixo no schema das
-- tabelas, com o pg_temp no fim, para ninguém a enganar com uma tabela
-- temporária do mesmo nome.
-- +goose StatementBegin
DO $do$
BEGIN
  EXECUTE format($f$
    CREATE FUNCTION audit_clear_old_ips() RETURNS bigint
    LANGUAGE sql SECURITY DEFINER
    SET search_path = %I, pg_temp
    AS $body$
      WITH cleared AS (
        UPDATE audit_log SET ip = NULL
        WHERE ip IS NOT NULL AND created_at < now() - interval '90 days'
        RETURNING 1
      )
      SELECT count(*) FROM cleared
    $body$
  $f$, current_schema());
END $do$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION audit_clear_old_ips() FROM PUBLIC;

-- O papel app (o da API) fica só com INSERT e SELECT, e com EXECUTE na função.
-- O papel só existe no compose e na Neon, não no PostgreSQL dos testes.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'app') THEN
    REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM app;
    GRANT EXECUTE ON FUNCTION audit_clear_old_ips() TO app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION audit_clear_old_ips();
DROP TABLE audit_log;
DROP FUNCTION audit_log_append_only();
