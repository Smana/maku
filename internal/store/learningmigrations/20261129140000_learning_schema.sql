-- Learning control-plane schema (developer-journey learning design, A2, A3, A8, A13, A25).
-- Owned by learning_owner inside schema learning; zero grants on public room tables and zero
-- grants to rooms_broker or rooms_retention.

CREATE TABLE learning.episodes (
    id                text PRIMARY KEY,
    repository        text NOT NULL,
    data_class        text NOT NULL CHECK (data_class IN ('public', 'internal')),
    stage             text NOT NULL CHECK (stage IN ('intake', 'scope', 'implement', 'verify', 'review', 'handoff', 'merge', 'post_merge')),
    event_type        text NOT NULL CHECK (event_type IN (
        'scope_bounce', 'issue_revision', 'room_steer', 'review_changes',
        'check_failed', 'ci_fix', 'human_review', 'human_commit',
        'takeover', 'accepted_remediation', 'manual_dispute', 'variant_rollback'
    )),
    actor_standing    text NOT NULL CHECK (actor_standing IN ('maintainer', 'writer', 'other', 'system')),
    task_id           text NOT NULL DEFAULT '',
    room_id           text NOT NULL DEFAULT '',
    run_id            text NOT NULL DEFAULT '',
    source_ref        text NOT NULL,
    source_hash       text NOT NULL,
    duplicate_cluster text NOT NULL DEFAULT '',
    failure_kind      text NOT NULL DEFAULT '',
    is_holdout        boolean NOT NULL DEFAULT false,
    attestation       jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at        timestamptz NOT NULL DEFAULT now(),
    expires_at        timestamptz,
    tombstoned_at     timestamptz,
    UNIQUE (repository, event_type, source_ref, source_hash)
);

CREATE INDEX learning_episodes_repo_created_idx ON learning.episodes (repository, created_at DESC);
CREATE INDEX learning_episodes_repo_holdout_idx ON learning.episodes (repository, is_holdout, created_at DESC);

CREATE TABLE learning.claims (
    id                text PRIMARY KEY,
    repository        text NOT NULL,
    scope_type        text NOT NULL CHECK (scope_type IN ('repository', 'personal', 'federated')),
    owner_subject     text NOT NULL DEFAULT '',
    data_class        text NOT NULL CHECK (data_class IN ('public', 'internal')),
    stage             text NOT NULL CHECK (stage IN ('intake', 'scope', 'implement', 'verify', 'review', 'handoff', 'merge', 'post_merge')),
    role              text NOT NULL CHECK (role IN ('implementer', 'reviewer', 'tester', 'scoper', 'all')),
    kind              text NOT NULL CHECK (kind IN (
        'implementer_prevention', 'reviewer_precision', 'verification_gap',
        'intake_gap', 'handoff_gap', 'workflow_friction', 'harness_defect', 'personal_preference'
    )),
    paths             text[] NOT NULL DEFAULT '{}'::text[],
    symbols           text[] NOT NULL DEFAULT '{}'::text[],
    task_class        text NOT NULL DEFAULT '',
    friction          text NOT NULL,
    lesson            text NOT NULL,
    verification      text NOT NULL DEFAULT '',
    content_sha       text NOT NULL,
    status            text NOT NULL CHECK (status IN (
        'quarantined', 'evaluating', 'active', 'disputed',
        'suspended', 'codified', 'retired', 'rejected'
    )),
    version           integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    validity_epoch    text NOT NULL DEFAULT '',
    last_evaluation_id text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    last_confirmed_at timestamptz,
    last_used_at      timestamptz,
    expires_at        timestamptz,
    tombstoned_at     timestamptz,
    CHECK ((scope_type = 'personal') = (owner_subject <> ''))
);

CREATE INDEX learning_claims_repo_status_idx ON learning.claims (repository, status, stage, role);

CREATE TABLE learning.claim_history (
    seq               bigserial PRIMARY KEY,
    claim_id          text NOT NULL REFERENCES learning.claims (id) ON DELETE CASCADE,
    repository        text NOT NULL,
    version           integer NOT NULL CHECK (version >= 1),
    status            text NOT NULL,
    content_sha       text NOT NULL,
    lesson            text NOT NULL,
    verification      text NOT NULL DEFAULT '',
    actor_role        text NOT NULL,
    evaluation_id     text NOT NULL DEFAULT '',
    reason_code       text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (claim_id, version)
);

CREATE INDEX learning_claim_history_repo_idx ON learning.claim_history (repository, claim_id, version DESC);

CREATE TABLE learning.edges (
    id                text PRIMARY KEY,
    repository        text NOT NULL,
    from_type         text NOT NULL CHECK (from_type IN ('episode', 'claim', 'adaptation', 'evaluation')),
    from_id           text NOT NULL,
    to_type           text NOT NULL CHECK (to_type IN ('episode', 'claim', 'adaptation', 'evaluation')),
    to_id             text NOT NULL,
    relation          text NOT NULL CHECK (relation IN (
        'derived_from', 'supports', 'contradicts', 'validated_by',
        'applied_in', 'supersedes', 'codified_by'
    )),
    actor_role        text NOT NULL,
    evaluation_id     text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (repository, from_type, from_id, to_type, to_id, relation)
);

CREATE INDEX learning_edges_repo_from_idx ON learning.edges (repository, from_type, from_id);
CREATE INDEX learning_edges_repo_to_idx ON learning.edges (repository, to_type, to_id);

CREATE TABLE learning.retrievals (
    id                text PRIMARY KEY,
    repository        text NOT NULL,
    run_id            text NOT NULL,
    task_id           text NOT NULL DEFAULT '',
    stage             text NOT NULL,
    manifest_sha      text NOT NULL,
    variant_sha       text NOT NULL DEFAULT '',
    policy_hash       text NOT NULL DEFAULT '',
    outcome           text NOT NULL CHECK (outcome IN ('applied', 'abstained', 'unavailable', 'without_recall')),
    abstention_reason text NOT NULL DEFAULT '',
    candidate_count   integer NOT NULL DEFAULT 0 CHECK (candidate_count >= 0),
    selected_ids      text[] NOT NULL DEFAULT '{}'::text[],
    scores            jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at        timestamptz NOT NULL DEFAULT now(),
    expires_at        timestamptz,
    tombstoned_at     timestamptz
);

CREATE INDEX learning_retrievals_repo_run_idx ON learning.retrievals (repository, run_id, created_at DESC);

CREATE TABLE learning.adaptations (
    id                     text PRIMARY KEY,
    repository             text NOT NULL,
    kind                   text NOT NULL CHECK (kind IN ('lesson-retrieval', 'prompt', 'skill', 'workflow', 'check', 'harness-code')),
    data_class             text NOT NULL CHECK (data_class IN ('public', 'internal')),
    base_commit            text NOT NULL,
    commit_sha             text NOT NULL,
    content_sha            text NOT NULL,
    image_digest           text NOT NULL DEFAULT '',
    experiment_policy_hash text NOT NULL,
    validity_epoch         text NOT NULL DEFAULT '',
    status                 text NOT NULL CHECK (status IN ('draft', 'evaluating', 'canary', 'current', 'superseded', 'rolled_back', 'rejected')),
    metadata               jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX learning_adaptations_repo_status_idx ON learning.adaptations (repository, kind, status);

CREATE TABLE learning.evaluations (
    id                     text PRIMARY KEY,
    repository             text NOT NULL,
    candidate_type         text NOT NULL CHECK (candidate_type IN ('claim', 'adaptation')),
    candidate_id           text NOT NULL,
    phase                  text NOT NULL CHECK (phase IN ('replay', 'shadow', 'canary')),
    data_class             text NOT NULL CHECK (data_class IN ('public', 'internal')),
    baseline_sha           text NOT NULL,
    corpus_version         text NOT NULL,
    experiment_policy_hash text NOT NULL,
    manifest_sha           text NOT NULL,
    manifest               jsonb NOT NULL,
    primary_endpoint       text NOT NULL,
    samples_candidate      integer NOT NULL DEFAULT 0 CHECK (samples_candidate >= 0),
    samples_control        integer NOT NULL DEFAULT 0 CHECK (samples_control >= 0),
    effect_estimate        double precision NOT NULL DEFAULT 0,
    ci_low                 double precision NOT NULL DEFAULT 0,
    ci_high                double precision NOT NULL DEFAULT 0,
    guardrails_passed      boolean NOT NULL DEFAULT false,
    adversarial_passed     boolean NOT NULL DEFAULT false,
    decision               text NOT NULL CHECK (decision IN ('pending', 'admit_canary', 'promote', 'reject', 'not_evaluable', 'rolled_back')),
    reason_code            text NOT NULL DEFAULT '',
    evaluator_role         text NOT NULL CHECK (evaluator_role = 'learning_evaluate'),
    evaluator_model_family text NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX learning_evaluations_repo_cand_idx ON learning.evaluations (repository, candidate_type, candidate_id, created_at DESC);

CREATE TABLE learning.variants (
    scope_key              text PRIMARY KEY,
    repository             text NOT NULL,
    task_class             text NOT NULL DEFAULT '',
    role                   text NOT NULL DEFAULT '',
    current_sha            text NOT NULL,
    previous_sha           text NOT NULL DEFAULT '',
    canary_sha             text NOT NULL DEFAULT '',
    canary_evaluation_id   text NOT NULL DEFAULT '',
    current_evaluation_id  text NOT NULL DEFAULT '',
    experiment_policy_hash text NOT NULL DEFAULT '',
    validity_epoch         text NOT NULL DEFAULT '',
    version                integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    updated_by_role        text NOT NULL,
    UNIQUE (repository, task_class, role)
);

CREATE INDEX learning_variants_repo_idx ON learning.variants (repository);

CREATE TABLE learning.disputes (
    id                  text PRIMARY KEY,
    repository          text NOT NULL,
    scope               text NOT NULL CHECK (scope IN ('run', 'lesson', 'adaptation', 'repository')),
    target_id           text NOT NULL,
    action              text NOT NULL CHECK (action IN (
        'not_relevant_here', 'stop_lesson', 'rollback_adaptation',
        'undo_dispute', 'without_recall', 'pause_learning'
    )),
    actor_subject       text NOT NULL,
    reason_code         text NOT NULL DEFAULT '',
    sanitized_reason    text NOT NULL DEFAULT '',
    containment_applied text NOT NULL DEFAULT '',
    undone_dispute_id   text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX learning_disputes_repo_target_idx ON learning.disputes (repository, target_id, created_at DESC);

CREATE TABLE learning.promotions (
    seq                    bigserial PRIMARY KEY,
    repository             text NOT NULL,
    scope_key              text NOT NULL,
    action                 text NOT NULL CHECK (action IN ('promote', 'canary_start', 'rollback', 'breaker_trip')),
    from_sha               text NOT NULL,
    to_sha                 text NOT NULL,
    evaluation_id          text NOT NULL DEFAULT '',
    dispute_id             text NOT NULL DEFAULT '',
    experiment_policy_hash text NOT NULL DEFAULT '',
    triggered_by           text NOT NULL,
    actor_role             text NOT NULL,
    reason_code            text NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX learning_promotions_repo_scope_idx ON learning.promotions (repository, scope_key, seq DESC);

CREATE TABLE learning.budget_days (
    utc_day           text NOT NULL,
    repository        text NOT NULL,
    worker            text NOT NULL CHECK (worker IN ('reflect', 'evaluate', 'promote', 'sandbox')),
    reserved_micro_usd bigint NOT NULL DEFAULT 0 CHECK (reserved_micro_usd >= 0),
    spent_micro_usd    bigint NOT NULL DEFAULT 0 CHECK (spent_micro_usd >= 0),
    settled_micro_usd  bigint NOT NULL DEFAULT 0 CHECK (settled_micro_usd >= 0),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (utc_day, repository, worker)
);

CREATE TABLE learning.holdout_tasks (
    id                text PRIMARY KEY,
    repository        text NOT NULL,
    corpus_version    text NOT NULL,
    data_class        text NOT NULL CHECK (data_class IN ('public', 'internal')),
    task_id           text NOT NULL,
    duplicate_cluster text NOT NULL,
    failure_kind      text NOT NULL,
    base_commit       text NOT NULL DEFAULT '',
    payload           jsonb NOT NULL DEFAULT '{}'::jsonb,
    use_count         integer NOT NULL DEFAULT 0 CHECK (use_count >= 0),
    max_uses          integer NOT NULL DEFAULT 10 CHECK (max_uses >= 1),
    created_at        timestamptz NOT NULL DEFAULT now(),
    retired_at        timestamptz,
    UNIQUE (repository, corpus_version, task_id)
);

CREATE INDEX learning_holdout_repo_corpus_idx ON learning.holdout_tasks (repository, corpus_version, failure_kind);

CREATE TABLE learning.breakers (
    scope_key       text PRIMARY KEY,
    repository      text NOT NULL,
    task_class      text NOT NULL DEFAULT '',
    role            text NOT NULL DEFAULT '',
    state           text NOT NULL CHECK (state IN ('closed', 'open')),
    reason_code     text NOT NULL DEFAULT '',
    rejected_streak integer NOT NULL DEFAULT 0 CHECK (rejected_streak >= 0),
    rollback_rate   double precision NOT NULL DEFAULT 0,
    dispute_rate    double precision NOT NULL DEFAULT 0,
    validity_epoch  text NOT NULL DEFAULT '',
    tripped_at      timestamptz,
    recovered_at    timestamptz,
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX learning_breakers_repo_idx ON learning.breakers (repository, state);

-- Append-only guard for immutable history tables (A3, A13).
CREATE FUNCTION learning.forbid_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'learning.% is append-only: % is forbidden', TG_TABLE_NAME, TG_OP
        USING ERRCODE = '42501';
END;
$$;

CREATE TRIGGER learning_evaluations_append_only
    BEFORE UPDATE OR DELETE ON learning.evaluations
    FOR EACH ROW EXECUTE FUNCTION learning.forbid_mutation();

CREATE TRIGGER learning_promotions_append_only
    BEFORE UPDATE OR DELETE ON learning.promotions
    FOR EACH ROW EXECUTE FUNCTION learning.forbid_mutation();

CREATE TRIGGER learning_disputes_append_only
    BEFORE UPDATE OR DELETE ON learning.disputes
    FOR EACH ROW EXECUTE FUNCTION learning.forbid_mutation();

CREATE TRIGGER learning_claim_history_no_update
    BEFORE UPDATE ON learning.claim_history
    FOR EACH ROW EXECUTE FUNCTION learning.forbid_mutation();

-- Role-enforced authority guards on claims (A3):
-- learning_reflect writes quarantined/evaluating/disputed/suspended/retired/rejected only, never active/codified.
-- learning_api only disputes, suspends, or undoes a dispute, never inserts or activates a quarantined claim.
-- learning_promote alone activates or codifies a claim, with an evaluation_id recorded.
CREATE FUNCTION learning.enforce_claim_authority() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF current_user = 'learning_reflect' THEN
        IF NEW.status IN ('active', 'codified') THEN
            RAISE EXCEPTION 'learning_reflect cannot transition claim to %', NEW.status
                USING ERRCODE = '42501';
        END IF;
    ELSIF current_user = 'learning_api' THEN
        IF TG_OP = 'INSERT' THEN
            RAISE EXCEPTION 'learning_api cannot create claims'
                USING ERRCODE = '42501';
        END IF;
        IF NEW.status NOT IN ('disputed', 'suspended', 'active', 'retired') THEN
            RAISE EXCEPTION 'learning_api cannot transition claim to %', NEW.status
                USING ERRCODE = '42501';
        END IF;
        IF NEW.status = 'active' AND OLD.status NOT IN ('disputed', 'suspended') THEN
            RAISE EXCEPTION 'learning_api cannot activate a non-disputed claim (was %)', OLD.status
                USING ERRCODE = '42501';
        END IF;
    ELSIF current_user = 'learning_promote' THEN
        IF NEW.status IN ('active', 'codified') AND coalesce(NEW.last_evaluation_id, '') = '' THEN
            RAISE EXCEPTION 'promoting claim to % requires last_evaluation_id', NEW.status
                USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER learning_claims_authority
    BEFORE INSERT OR UPDATE ON learning.claims
    FOR EACH ROW EXECUTE FUNCTION learning.enforce_claim_authority();

-- Role-enforced rollback guard on variants (A3):
-- learning_api may ONLY roll back current_sha to OLD.previous_sha, clearing canary_sha, with a
-- rollback dispute id set in the same transaction. Forward promotion belongs to learning_promote.
CREATE FUNCTION learning.enforce_variant_authority() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF current_user = 'learning_api' THEN
        IF TG_OP = 'INSERT' THEN
            RAISE EXCEPTION 'learning_api cannot insert variants'
                USING ERRCODE = '42501';
        END IF;
        IF coalesce(OLD.previous_sha, '') = '' THEN
            RAISE EXCEPTION 'learning_api rollback requires a recorded previous_sha'
                USING ERRCODE = '42501';
        END IF;
        IF NEW.current_sha <> OLD.previous_sha OR NEW.canary_sha <> '' THEN
            RAISE EXCEPTION 'learning_api may only restore previous_sha (%) and clear canary', OLD.previous_sha
                USING ERRCODE = '42501';
        END IF;
        IF coalesce(current_setting('maku.rollback_dispute_id', true), '') = '' THEN
            RAISE EXCEPTION 'learning_api rollback requires maku.rollback_dispute_id in the same transaction'
                USING ERRCODE = '42501';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER learning_variants_authority
    BEFORE INSERT OR UPDATE ON learning.variants
    FOR EACH ROW EXECUTE FUNCTION learning.enforce_variant_authority();

-- Role-enforced guard on promotions log (A3): learning_api inserts rollback entries only.
CREATE FUNCTION learning.enforce_promotion_authority() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF current_user = 'learning_api' AND NEW.action <> 'rollback' THEN
        RAISE EXCEPTION 'learning_api may record rollback promotions only, not %', NEW.action
            USING ERRCODE = '42501';
    END IF;
    IF NEW.actor_role <> current_user THEN
        RAISE EXCEPTION 'actor_role % must match current_user %', NEW.actor_role, current_user
            USING ERRCODE = '42501';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER learning_promotions_authority
    BEFORE INSERT ON learning.promotions
    FOR EACH ROW EXECUTE FUNCTION learning.enforce_promotion_authority();

-- Row-level security for delete-only retention (A13) and holdout episode isolation (A8).
ALTER TABLE learning.episodes ENABLE ROW LEVEL SECURITY;
ALTER TABLE learning.episodes FORCE ROW LEVEL SECURITY;
ALTER TABLE learning.claims ENABLE ROW LEVEL SECURITY;
ALTER TABLE learning.claims FORCE ROW LEVEL SECURITY;
ALTER TABLE learning.retrievals ENABLE ROW LEVEL SECURITY;
ALTER TABLE learning.retrievals FORCE ROW LEVEL SECURITY;

-- Operational roles see non-holdout episodes for reflect, all episodes for evaluate/api/promote.
CREATE POLICY episodes_api_all ON learning.episodes FOR ALL TO learning_api USING (true) WITH CHECK (true);
CREATE POLICY episodes_reflect_non_holdout ON learning.episodes FOR ALL TO learning_reflect USING (NOT is_holdout) WITH CHECK (NOT is_holdout);
CREATE POLICY episodes_evaluate_read ON learning.episodes FOR SELECT TO learning_evaluate USING (true);
CREATE POLICY episodes_promote_read ON learning.episodes FOR SELECT TO learning_promote USING (true);
CREATE POLICY episodes_retention_expired ON learning.episodes FOR SELECT TO learning_retention USING ((expires_at IS NOT NULL AND expires_at <= now()) OR tombstoned_at IS NOT NULL);
CREATE POLICY episodes_retention_delete ON learning.episodes FOR DELETE TO learning_retention USING ((expires_at IS NOT NULL AND expires_at <= now()) OR tombstoned_at IS NOT NULL);

CREATE POLICY claims_api_all ON learning.claims FOR ALL TO learning_api USING (true) WITH CHECK (true);
CREATE POLICY claims_reflect_all ON learning.claims FOR ALL TO learning_reflect USING (true) WITH CHECK (true);
CREATE POLICY claims_evaluate_read ON learning.claims FOR SELECT TO learning_evaluate USING (true);
CREATE POLICY claims_promote_all ON learning.claims FOR ALL TO learning_promote USING (true) WITH CHECK (true);
CREATE POLICY claims_retention_expired ON learning.claims FOR SELECT TO learning_retention USING ((expires_at IS NOT NULL AND expires_at <= now()) OR tombstoned_at IS NOT NULL);
CREATE POLICY claims_retention_delete ON learning.claims FOR DELETE TO learning_retention USING ((expires_at IS NOT NULL AND expires_at <= now()) OR tombstoned_at IS NOT NULL);

CREATE POLICY retrievals_api_all ON learning.retrievals FOR ALL TO learning_api USING (true) WITH CHECK (true);
CREATE POLICY retrievals_reflect_read ON learning.retrievals FOR SELECT TO learning_reflect USING (true);
CREATE POLICY retrievals_evaluate_read ON learning.retrievals FOR SELECT TO learning_evaluate USING (true);
CREATE POLICY retrievals_promote_read ON learning.retrievals FOR SELECT TO learning_promote USING (true);
CREATE POLICY retrievals_retention_expired ON learning.retrievals FOR SELECT TO learning_retention USING ((expires_at IS NOT NULL AND expires_at <= now()) OR tombstoned_at IS NOT NULL);
CREATE POLICY retrievals_retention_delete ON learning.retrievals FOR DELETE TO learning_retention USING ((expires_at IS NOT NULL AND expires_at <= now()) OR tombstoned_at IS NOT NULL);

-- Least-privilege table and sequence grants per login role (A3, A8, A13).
REVOKE ALL ON SCHEMA learning FROM PUBLIC;
GRANT USAGE ON SCHEMA learning TO learning_api, learning_reflect, learning_evaluate, learning_promote, learning_retention;

-- learning_api: episode ingestion, read learning state, disputes/stops, rollback via trigger, write-only holdout ingestion.
GRANT SELECT, INSERT ON learning.episodes TO learning_api;
GRANT SELECT, UPDATE ON learning.claims TO learning_api;
GRANT SELECT, INSERT ON learning.claim_history TO learning_api;
GRANT USAGE, SELECT ON SEQUENCE learning.claim_history_seq_seq TO learning_api;
GRANT SELECT ON learning.edges TO learning_api;
GRANT SELECT, INSERT ON learning.retrievals TO learning_api;
GRANT SELECT ON learning.adaptations TO learning_api;
GRANT SELECT ON learning.evaluations TO learning_api;
GRANT SELECT, UPDATE ON learning.variants TO learning_api;
GRANT SELECT, INSERT ON learning.disputes TO learning_api;
GRANT SELECT, INSERT ON learning.promotions TO learning_api;
GRANT USAGE, SELECT ON SEQUENCE learning.promotions_seq_seq TO learning_api;
GRANT SELECT ON learning.budget_days TO learning_api;
GRANT SELECT ON learning.breakers TO learning_api;
GRANT INSERT ON learning.holdout_tasks TO learning_api;

-- learning_reflect: episodes, quarantined claims/history/edges, draft adaptations, reflect budget; NO holdout, NO delete, NO evaluate/promote.
GRANT SELECT, INSERT, UPDATE ON learning.episodes TO learning_reflect;
GRANT SELECT, INSERT, UPDATE ON learning.claims TO learning_reflect;
GRANT SELECT, INSERT ON learning.claim_history TO learning_reflect;
GRANT USAGE, SELECT ON SEQUENCE learning.claim_history_seq_seq TO learning_reflect;
GRANT SELECT, INSERT ON learning.edges TO learning_reflect;
GRANT SELECT ON learning.retrievals TO learning_reflect;
GRANT SELECT, INSERT, UPDATE ON learning.adaptations TO learning_reflect;
GRANT SELECT (id, repository, candidate_type, candidate_id, phase, decision, reason_code, created_at) ON learning.evaluations TO learning_reflect;
GRANT SELECT ON learning.variants TO learning_reflect;
GRANT SELECT ON learning.disputes TO learning_reflect;
GRANT SELECT, INSERT, UPDATE ON learning.budget_days TO learning_reflect;
GRANT SELECT ON learning.breakers TO learning_reflect;

-- learning_evaluate: ONLY role that reads learning.holdout_tasks and inserts into learning.evaluations.
GRANT SELECT ON learning.episodes TO learning_evaluate;
GRANT SELECT ON learning.claims TO learning_evaluate;
GRANT SELECT ON learning.claim_history TO learning_evaluate;
GRANT SELECT, INSERT ON learning.edges TO learning_evaluate;
GRANT SELECT ON learning.retrievals TO learning_evaluate;
GRANT SELECT ON learning.adaptations TO learning_evaluate;
GRANT SELECT, INSERT ON learning.evaluations TO learning_evaluate;
GRANT SELECT ON learning.variants TO learning_evaluate;
GRANT SELECT ON learning.disputes TO learning_evaluate;
GRANT SELECT, INSERT, UPDATE ON learning.budget_days TO learning_evaluate;
GRANT SELECT, INSERT, UPDATE ON learning.holdout_tasks TO learning_evaluate;
GRANT SELECT ON learning.breakers TO learning_evaluate;

-- learning_promote: atomic active claims, variants, promotions, breakers; NO holdout, NO evaluation insert, NO delete.
GRANT SELECT ON learning.episodes TO learning_promote;
GRANT SELECT, UPDATE ON learning.claims TO learning_promote;
GRANT SELECT, INSERT ON learning.claim_history TO learning_promote;
GRANT USAGE, SELECT ON SEQUENCE learning.claim_history_seq_seq TO learning_promote;
GRANT SELECT, INSERT ON learning.edges TO learning_promote;
GRANT SELECT ON learning.retrievals TO learning_promote;
GRANT SELECT, UPDATE ON learning.adaptations TO learning_promote;
GRANT SELECT ON learning.evaluations TO learning_promote;
GRANT SELECT, INSERT, UPDATE ON learning.variants TO learning_promote;
GRANT SELECT, INSERT ON learning.disputes TO learning_promote;
GRANT SELECT, INSERT ON learning.promotions TO learning_promote;
GRANT USAGE, SELECT ON SEQUENCE learning.promotions_seq_seq TO learning_promote;
GRANT SELECT, INSERT, UPDATE ON learning.budget_days TO learning_promote;
GRANT SELECT, INSERT, UPDATE ON learning.breakers TO learning_promote;

-- learning_retention: delete-only on RLS-filtered expired/tombstoned learning rows; zero room privileges.
GRANT SELECT, DELETE ON learning.episodes TO learning_retention;
GRANT SELECT, DELETE ON learning.claims TO learning_retention;
GRANT SELECT, DELETE ON learning.retrievals TO learning_retention;
