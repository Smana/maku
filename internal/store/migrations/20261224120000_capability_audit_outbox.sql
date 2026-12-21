-- v2 capability extensions: independent_review approval mode, 512-byte v2 finding schemas,
-- and external audit export outbox with capacity backpressure preserving outcomes and revocations.

ALTER TABLE capability_grants
    DROP CONSTRAINT IF EXISTS capability_grants_approval_check,
    ADD CONSTRAINT capability_grants_approval_check
        CHECK (approval IN ('preauthorized', 'review', 'independent_review')),
    DROP CONSTRAINT IF EXISTS capability_grants_max_result_bytes_check,
    ADD CONSTRAINT capability_grants_max_result_bytes_check
        CHECK (max_result_bytes BETWEEN 1 AND 512);

CREATE TABLE capability_audit_outbox (
    id              BIGSERIAL PRIMARY KEY,
    audit_id        BIGINT      NOT NULL REFERENCES capability_audit(event_id) ON DELETE CASCADE,
    priority        SMALLINT    NOT NULL DEFAULT 1 CHECK (priority IN (1, 2)),
    payload         JSONB       NOT NULL,
    attempts        INT         NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX capability_audit_outbox_pending_idx
    ON capability_audit_outbox (next_attempt_at, priority DESC, id ASC)
    WHERE delivered_at IS NULL;

ALTER TABLE capability_audit_outbox ENABLE ROW LEVEL SECURITY;

CREATE POLICY capability_audit_outbox_broker_rw ON capability_audit_outbox
    FOR ALL TO rooms_broker
    USING (true)
    WITH CHECK (true);

CREATE POLICY capability_audit_outbox_retention_read ON capability_audit_outbox
    FOR SELECT TO rooms_retention
    USING (delivered_at IS NOT NULL);

CREATE POLICY capability_audit_outbox_retention_del ON capability_audit_outbox
    FOR DELETE TO rooms_retention
    USING (delivered_at IS NOT NULL AND delivered_at < now() - interval '14 days');

GRANT SELECT, INSERT, UPDATE, DELETE ON capability_audit_outbox TO rooms_broker;
GRANT USAGE, SELECT ON SEQUENCE capability_audit_outbox_id_seq TO rooms_broker;
GRANT SELECT, DELETE ON capability_audit_outbox TO rooms_retention;
