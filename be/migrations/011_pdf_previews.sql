CREATE TABLE IF NOT EXISTS pdf_previews (
 id text PRIMARY KEY,
 owner_id text NOT NULL,
 filename text NOT NULL,
 language text NOT NULL CHECK (language IN ('en','vi')),
 status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','processing','ready','failed')),
 progress integer NOT NULL DEFAULT 0,
 message text NOT NULL DEFAULT '',
 result jsonb,
 recording_id text REFERENCES recordings(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now()
);
