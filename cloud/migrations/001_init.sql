CREATE TABLE IF NOT EXISTS users (
 id uuid PRIMARY KEY, login text NOT NULL UNIQUE, email text NOT NULL UNIQUE,
 password_hash text NOT NULL, status text NOT NULL DEFAULT 'active',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS devices (
 id uuid PRIMARY KEY, user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name text NOT NULL, platform text NOT NULL, app_version text NOT NULL DEFAULT '',
 status text NOT NULL DEFAULT 'active', created_at timestamptz NOT NULL DEFAULT now(), last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sessions (
 id uuid PRIMARY KEY, user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 device_id uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE, token_hash bytea NOT NULL UNIQUE,
 refresh_hash bytea NOT NULL UNIQUE,
 expires_at timestamptz NOT NULL, revoked_at timestamptz
);
CREATE TABLE IF NOT EXISTS sync_events (
 event_id uuid NOT NULL, user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 device_id uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE, entity_type text NOT NULL,
 service text NOT NULL, track_id text NOT NULL, operation text NOT NULL, payload jsonb,
 server_sequence bigint GENERATED ALWAYS AS IDENTITY, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,event_id), UNIQUE(user_id,server_sequence)
);
CREATE TABLE IF NOT EXISTS favorite_state (
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE, service text NOT NULL, track_id text NOT NULL,
 deleted boolean NOT NULL, payload jsonb, server_sequence bigint NOT NULL, PRIMARY KEY(user_id,service,track_id)
);
CREATE INDEX IF NOT EXISTS sync_events_user_seq ON sync_events(user_id,server_sequence);
