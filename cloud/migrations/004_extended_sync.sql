CREATE TABLE IF NOT EXISTS cloud_entity_state (
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 entity_type text NOT NULL, entity_key text NOT NULL,
 deleted boolean NOT NULL, payload jsonb NOT NULL,
 server_sequence bigint NOT NULL,
 PRIMARY KEY(user_id,entity_type,entity_key)
);
