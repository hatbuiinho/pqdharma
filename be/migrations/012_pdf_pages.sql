CREATE TABLE IF NOT EXISTS pdf_preview_pages (
 preview_id text NOT NULL REFERENCES pdf_previews(id) ON DELETE CASCADE,
 page integer NOT NULL CHECK (page > 0),
 content text NOT NULL,
 ocr boolean NOT NULL DEFAULT false,
 PRIMARY KEY(preview_id,page)
);
