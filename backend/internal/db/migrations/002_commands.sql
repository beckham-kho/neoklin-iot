CREATE TABLE commands (
    id          bigserial PRIMARY KEY,
    machine_id  bigint      NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    cmd         text        NOT NULL,
    payload     jsonb       NOT NULL,
    ref         text,
    status      text        NOT NULL DEFAULT 'pending',
    attempts    integer     NOT NULL DEFAULT 0,
    last_error  text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    sent_at     timestamptz,
    resolved_at timestamptz,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX commands_cmd_ref_idx ON commands (cmd, ref) WHERE ref IS NOT NULL;
CREATE INDEX commands_open_idx ON commands (id) WHERE status IN ('pending', 'sending');
CREATE INDEX commands_machine_idx ON commands (machine_id, id DESC);
