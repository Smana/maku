-- v2 external audit export outbox for capability_audit records.
-- Preserves high-priority outcome/revocation/release rows under capacity backpressure.

CREATE TABLE capability_audit_outbox (
    id              BIGSERIAL PRIMARY KEY,
    audit_id        BIGINT      NOT NULL REFERENCES capability_audit(id) ON DELETE CASCADE,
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

GRANT SELECT, INSERT, UPDATE ON capability_audit_outbox TO rooms_broker;
GRANT USAGE, SELECT ON SEQUENCE capability_audit_outbox_id_seq TO rooms_broker;
GRANT SELECT, DELETE ON capability_audit_outbox TO rooms_retention;
