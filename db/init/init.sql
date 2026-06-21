CREATE TABLE IF NOT EXISTS messages (
    id              uuid        NOT NULL DEFAULT gen_random_uuid(),
    conversation_id text        NOT NULL,   -- shard distribution column
    from_user_id    uuid        NOT NULL,
    to_user_id      uuid        NOT NULL,
    text            text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (conversation_id, id)       -- distribution col must be in PK
);
