-- External capabilities (v1): isolated grant ledger, operation reservations, version tombstones,
-- and append-only audit stream. Kept strictly separate from room history (events) and merge
-- approval memory (approval_grants). No foreign-key cascade from rooms so room deletion never
-- erases unresolved operations or audit history.

CREATE TABLE capability_versions (
  binding_id   text        PRIMARY KEY CHECK (length(binding_id) BETWEEN 3 AND 63),
  scope_digest text        NOT NULL CHECK (scope_digest ~ '^sha256:[0-9a-f]{64}$'),
  enrolled_at  timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION capability_versions_insert_only() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  RAISE EXCEPTION 'capability_versions rows are immutable tombstones'
    USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER capability_versions_no_update_delete
  BEFORE UPDATE OR DELETE ON capability_versions
  FOR EACH ROW EXECUTE FUNCTION capability_versions_insert_only();
CREATE TRIGGER capability_versions_no_truncate
  BEFORE TRUNCATE ON capability_versions
  FOR EACH STATEMENT EXECUTE FUNCTION capability_versions_insert_only();

CREATE TABLE capability_grants (
  grant_id          text        PRIMARY KEY CHECK (grant_id ~ '^[a-z0-9]{16,64}$'),
  version           integer     NOT NULL CHECK (version >= 1),
  state             text        NOT NULL CHECK (state IN ('pending', 'active', 'revoked', 'expired')),
  binding_id        text        NOT NULL REFERENCES capability_versions (binding_id),
  repository        text        NOT NULL CHECK (length(repository) BETWEEN 3 AND 201),
  task_name         text        NOT NULL CHECK (length(task_name) BETWEEN 1 AND 128),
  task_uid          text        NOT NULL CHECK (length(task_uid) BETWEEN 1 AND 128),
  room_id           text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  room_uid          text        NOT NULL CHECK (length(room_uid) BETWEEN 1 AND 128),
  run_id            text        NOT NULL DEFAULT '',
  run_uid           text        NOT NULL DEFAULT '',
  environment       text        NOT NULL CHECK (environment IN ('sandbox', 'staging', 'production')),
  target            text        NOT NULL CHECK (length(target) BETWEEN 1 AND 63),
  provider          text        NOT NULL CHECK (length(provider) BETWEEN 1 AND 63),
  operation         text        NOT NULL CHECK (length(operation) BETWEEN 1 AND 64),
  audience          text        NOT NULL CHECK (audience = 'room-history-v1'),
  output_schema     text        NOT NULL CHECK (length(output_schema) BETWEEN 1 AND 64),
  approval          text        NOT NULL CHECK (approval IN ('preauthorized', 'review')),
  review_groups     text[]      NOT NULL DEFAULT '{}',
  requester_issuer  text        NOT NULL CHECK (length(requester_issuer) BETWEEN 1 AND 256),
  requester_sub     text        NOT NULL CHECK (length(requester_sub) BETWEEN 1 AND 256),
  requester_kind    text        NOT NULL CHECK (requester_kind IN ('human', 'system')),
  reviewer_issuer   text        NOT NULL DEFAULT '',
  reviewer_sub      text        NOT NULL DEFAULT '',
  request_id        text        NOT NULL CHECK (length(request_id) BETWEEN 1 AND 128),
  scope_digest      text        NOT NULL CHECK (scope_digest ~ '^sha256:[0-9a-f]{64}$'),
  input_digest      text        NOT NULL CHECK (input_digest ~ '^sha256:[0-9a-f]{64}$'),
  inputs_json       jsonb       NOT NULL DEFAULT '{}'::jsonb,
  max_duration_ms   bigint      NOT NULL CHECK (max_duration_ms > 0),
  max_calls         integer     NOT NULL CHECK (max_calls >= 1),
  calls_spent       integer     NOT NULL DEFAULT 0 CHECK (calls_spent >= 0 AND calls_spent <= max_calls),
  max_concurrent    integer     NOT NULL CHECK (max_concurrent >= 1),
  max_result_bytes  integer     NOT NULL CHECK (max_result_bytes BETWEEN 1 AND 256),
  expires_at        timestamptz NOT NULL,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (requester_issuer, requester_sub, requester_kind, request_id)
);

CREATE INDEX capability_grants_open ON capability_grants (state, expires_at, grant_id);
CREATE INDEX capability_grants_room ON capability_grants (room_id, state, created_at);
CREATE INDEX capability_grants_target_state ON capability_grants (target, state);

CREATE TABLE capability_operations (
  operation_id   text        PRIMARY KEY CHECK (operation_id ~ '^[a-z0-9_-]{8,96}$'),
  grant_id       text        NOT NULL REFERENCES capability_grants (grant_id),
  attempt_id     text        NOT NULL DEFAULT '',
  provider_id    text        NOT NULL CHECK (length(provider_id) BETWEEN 1 AND 63),
  state          text        NOT NULL CHECK (state IN ('reserved', 'completed', 'failed', 'unknown', 'held', 'cancelled')),
  reason         text        NOT NULL DEFAULT '' CHECK (length(reason) <= 128),
  correlation_id text        NOT NULL DEFAULT '' CHECK (length(correlation_id) <= 128),
  schema_id      text        NOT NULL DEFAULT '' CHECK (length(schema_id) <= 64),
  finding_digest text        NOT NULL DEFAULT '' CHECK (finding_digest = '' OR finding_digest ~ '^sha256:[0-9a-f]{64}$'),
  released       boolean     NOT NULL DEFAULT false,
  released_seq   bigint      NOT NULL DEFAULT 0 CHECK (released_seq >= 0),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX capability_operations_grant ON capability_operations (grant_id, created_at);
CREATE INDEX capability_operations_open ON capability_operations (state, updated_at);

CREATE TABLE capability_audit (
  event_id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  grant_id            text        NOT NULL DEFAULT '',
  operation_id        text        NOT NULL DEFAULT '',
  action              text        NOT NULL CHECK (action IN ('enroll', 'propose', 'approve', 'deny', 'reserve', 'complete', 'unknown', 'reconcile', 'hold', 'revoke', 'expire', 'release')),
  actor_issuer        text        NOT NULL DEFAULT '',
  actor_sub           text        NOT NULL DEFAULT '',
  actor_kind          text        NOT NULL CHECK (actor_kind IN ('human', 'system')),
  request_id          text        NOT NULL DEFAULT '',
  confirmation_digest text        NOT NULL DEFAULT '',
  decision            text        NOT NULL CHECK (decision IN ('allowed', 'denied', 'recorded')),
  reason              text        NOT NULL DEFAULT '' CHECK (length(reason) <= 128),
  scope_digest        text        NOT NULL DEFAULT '',
  input_digest        text        NOT NULL DEFAULT '',
  correlation_id      text        NOT NULL DEFAULT '',
  outcome_state       text        NOT NULL DEFAULT '',
  finding_digest      text        NOT NULL DEFAULT '',
  destination         text        NOT NULL DEFAULT '',
  at                  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX capability_audit_grant ON capability_audit (grant_id, event_id);
CREATE UNIQUE INDEX capability_audit_human_confirm
  ON capability_audit (actor_issuer, actor_sub, request_id)
  WHERE actor_kind = 'human' AND request_id <> '' AND action IN ('approve', 'deny', 'release');

CREATE FUNCTION capability_audit_insert_only() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  IF TG_OP = 'DELETE' AND current_user = 'rooms_retention' THEN
    RETURN OLD;
  END IF;
  RAISE EXCEPTION 'capability_audit is append-only for %', current_user
    USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER capability_audit_no_update_delete
  BEFORE UPDATE OR DELETE ON capability_audit
  FOR EACH ROW EXECUTE FUNCTION capability_audit_insert_only();
CREATE TRIGGER capability_audit_no_truncate
  BEFORE TRUNCATE ON capability_audit
  FOR EACH STATEMENT EXECUTE FUNCTION capability_audit_insert_only();

-- Broker role: insert-only on versions & audit, state transitions on grants & operations, never DELETE.
GRANT SELECT, INSERT ON capability_versions TO rooms_broker;
GRANT SELECT, INSERT, UPDATE ON capability_grants TO rooms_broker;
GRANT SELECT, INSERT, UPDATE ON capability_operations TO rooms_broker;
GRANT SELECT, INSERT ON capability_audit TO rooms_broker;

-- Retention role: purge only expired, resolved records; never touch capability_versions tombstones.
GRANT SELECT, DELETE ON capability_grants TO rooms_retention;
GRANT SELECT, DELETE ON capability_operations TO rooms_retention;
GRANT SELECT, DELETE ON capability_audit TO rooms_retention;

ALTER TABLE capability_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE capability_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE capability_operations ENABLE ROW LEVEL SECURITY;
ALTER TABLE capability_audit ENABLE ROW LEVEL SECURITY;

CREATE POLICY broker_read_capability_versions   ON capability_versions   FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_capability_versions  ON capability_versions   FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_capability_grants          ON capability_grants     FOR ALL    TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_capability_operations      ON capability_operations FOR ALL    TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_read_capability_audit      ON capability_audit      FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_capability_audit     ON capability_audit      FOR INSERT TO rooms_broker WITH CHECK (true);

CREATE POLICY retention_read_capability_grants ON capability_grants FOR SELECT TO rooms_retention USING (true);
CREATE POLICY retention_delete_capability_grants ON capability_grants FOR DELETE TO rooms_retention
  USING (
    state IN ('revoked', 'expired')
    AND expires_at < now() - interval '30 days'
    AND NOT EXISTS (
      SELECT 1 FROM capability_operations op
      WHERE op.grant_id = capability_grants.grant_id
        AND op.state IN ('reserved', 'unknown')
    )
  );
CREATE POLICY retention_read_capability_operations ON capability_operations FOR SELECT TO rooms_retention USING (true);
CREATE POLICY retention_delete_capability_operations ON capability_operations FOR DELETE TO rooms_retention
  USING (
    state NOT IN ('reserved', 'unknown')
    AND grant_id IN (
      SELECT grant_id FROM capability_grants
      WHERE state IN ('revoked', 'expired') AND expires_at < now() - interval '30 days'
    )
  );
CREATE POLICY retention_read_capability_audit ON capability_audit FOR SELECT TO rooms_retention USING (true);
CREATE POLICY retention_delete_capability_audit ON capability_audit FOR DELETE TO rooms_retention
  USING (
    at < now() - interval '90 days'
    AND (grant_id = '' OR grant_id NOT IN (SELECT grant_id FROM capability_grants))
  );
