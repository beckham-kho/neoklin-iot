CREATE TABLE machines (
    id           bigserial PRIMARY KEY,
    outlet_code  text        NOT NULL,
    machine_code text        NOT NULL,
    name         text        NOT NULL DEFAULT '',
    online       boolean     NOT NULL DEFAULT false,
    state        text        NOT NULL DEFAULT 'POWEROFF',
    course       integer     NOT NULL DEFAULT 0,
    remain       integer     NOT NULL DEFAULT 0,
    error        text        NOT NULL DEFAULT 'ERROR_NO',
    code         text        NOT NULL DEFAULT '',
    speed        integer     NOT NULL DEFAULT 1,
    reservable   boolean     NOT NULL DEFAULT false,
    payable      boolean     NOT NULL DEFAULT false,
    last_seen    timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (outlet_code, machine_code)
);

CREATE TABLE machine_events (
    id          bigserial PRIMARY KEY,
    machine_id  bigint      NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
    event       text        NOT NULL,
    type        text        NOT NULL,
    detail      text        NOT NULL DEFAULT '',
    device_ts   bigint      NOT NULL DEFAULT 0,
    received_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (machine_id, event, detail, device_ts)
);

CREATE INDEX machine_events_machine_idx ON machine_events (machine_id, id DESC);
