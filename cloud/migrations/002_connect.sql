CREATE TABLE IF NOT EXISTS player_presence (
 device_id uuid PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 remote_enabled boolean NOT NULL DEFAULT false,
 capabilities jsonb NOT NULL DEFAULT '[]', snapshot jsonb NOT NULL DEFAULT '{}',
 seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS player_presence_user ON player_presence(user_id,seen_at);
CREATE TABLE IF NOT EXISTS playback_owners (
 user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 device_id uuid REFERENCES devices(id) ON DELETE SET NULL,
 revision bigint NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS player_commands (
 id uuid PRIMARY KEY, user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 sender_device_id uuid NOT NULL REFERENCES devices(id), target_device_id uuid NOT NULL REFERENCES devices(id),
 kind text NOT NULL, arguments jsonb NOT NULL, status text NOT NULL DEFAULT 'pending',
 result text NOT NULL DEFAULT '', owner_revision bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL DEFAULT now()+interval '20 seconds',
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS player_commands_target ON player_commands(user_id,target_device_id,status,created_at);
