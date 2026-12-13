ALTER TABLE recording_shares ADD COLUMN IF NOT EXISTS role text NOT NULL DEFAULT 'viewer' CHECK (role IN ('viewer','editor'));
