# Local Vietnamese PDF OCR and speech

This deployment uses the existing Go API/PostgreSQL queue, a single OCR worker in
the API process, and a private `tts-vi` Python service. It does not expose a new
host port or require paid OCR/TTS APIs.

## Deployment

```sh
docker compose config --quiet
docker compose up -d --build api transcriber tts-vi web
```

Migration `011_pdf_previews.sql` is idempotent. The existing recordings, English
speech service, uploads and sharing permissions remain in use. The API image adds
Tesseract and the `vie`/`eng` language data. OCR subprocesses use one OpenMP thread.
The OCR worker uses a session advisory lock and recovers interrupted extraction.

`TTS_VI_CPUS=3`, `TTS_VI_CPU_THREADS=3`, `TTS_VI_MEMORY=4g` are defaults. The TTS
service serializes synthesis. The existing transcriber serializes durable audio
jobs. OCR runs independently, one page at a time; a preview can wait behind a
synthesis request because both use the same TTS lock. GPU access is not enabled.

`tts_vi_models` persists model downloads; `audio_uploads` persists source PDFs,
local MP3s and speech checkpoints. Source PDFs stay local even with MinIO enabled.
Back up both PostgreSQL and `audio_uploads` for source recovery. The reviewed
speech specification is in the processing job payload and audio source JSON.

## APIs

- `POST /api/pdf/preview`: multipart `pdf`, `language=vi|en`; HTTP 202 with `previewId`.
- `GET /api/pdf/previews/{previewId}`: owner-only status/progress and reviewed input.
- `GET /api/pdf/previews/latest`: latest unsubmitted, nonfailed preview for this user.
- `GET /api/pdf/previews/{previewId}/source`: owner-only original PDF.
- `POST /api/pdf/speech-preview`: short `text`, `language`, `voice`, `speed`; WAV.
- `POST /api/recordings/pdf`: existing specification, plus `language` and `previewId`.

Older clients omitting language on speech import continue to use English.
Language/voice pairs are validated before creating a job. A preview ID must belong
to the importing account and have the matching language and ready status.
GET preview endpoints do not bypass account ownership. Existing authentication
and origin checks apply to mutations.

## Limits and behavior

OCR has a 2-hour document timeout and at most two pending previews per user.
PDFs must be unlocked and have at most 300 pages. OCR handles printed text; unusual
fonts, low contrast, skew, multiple columns and Buddhist terminology need review.
The app preserves extracted wording, normalizes Unicode NFC, and does not use an
LLM to rewrite it. Original page order is preserved. English extraction keeps
speaker-label handling; Vietnamese extraction creates narrator phrases.

Paragraph boundaries come from each generated WAV's frame count. Vietnamese
wav2vec2 CTC alignment then gives each whitespace-separated word its own player
token for highlighting, seeking and looping. Audio inference uses short overlapping
windows to limit memory while retaining the original paragraph and audio. Words
without an acoustic anchor are explicitly marked as estimated. Model assets are
cached in the speech-model volume. English IPA controls remain hidden for these
recordings. Existing transcript corrections retain audio and segment boundaries.
Earlier recordings with a single token per paragraph can use **Tạo lại audio**
to apply word alignment.

## Verification

Run frontend checks/tests/build, Python unit tests and Go checks. PostgreSQL
integration tests use an isolated temporary schema via `TEST_DATABASE_URL`; they
include Vietnamese import/finalization and assert English IPA is never invoked.
The repository's sample fixture `imports/aaaS89avDVU/import.json` is absent on this
server, so the preexisting `TestSample` cannot run here; other Go tests can run with
`go test ./... -skip '^TestSample$'`.

The server has Xeon E3-1231 v3 (4 cores/8 threads, AVX2), 16 GB RAM and GTX 750 Ti
2 GB. Use FP32 CPU synthesis; do not select the VNNI-dependent INT8 model here.
Measure representative documents before increasing concurrency.

## Server acceptance run (2026-10-16)

- Built and deployed `api`, `transcriber`, `tts-vi` and `web`; public HTTPS library
  and health endpoint returned HTTP 200.
- Uploaded an image-only PDF containing Vietnamese Buddhist text. OCR produced
  “Nam mô Bổn Sư Thích Ca Mâu Ni Phật. Nguyện đem công đức này.”, created two speech
  segments, a playable 110,060-byte MP3 and a ready job at 100%.
- Verified source PDF ownership and anonymous denial before and after API restart;
  audio/transcript remained available after restart. Temporary test account,
  recording, source PDF and storage objects were removed afterward.
- Synthesized Hải Đăng at 1.15× in a separate container with `--network none` and
  `HF_HUB_OFFLINE=1`: succeeded using cached model files. WAV frame count matched
  its actual PCM length. Initial cold Mai Anh request took 17.07 s for 4.96 s of
  audio; these short samples are not a throughput guarantee for books.
- Observed idle loaded Vietnamese TTS memory around 1.1–1.5 GiB. The Vietnamese
  worker path avoids loading WhisperX/PyTorch or decoding the entire MP3 to RAM.
- Frontend: zero Svelte diagnostics, 22 tests passed, production build passed.
  Python: 15 tests, one existing opt-in skip. Go: vet passed; tests including real
  PostgreSQL isolated-schema integration passed with the absent sample test
  excluded as described above. `git diff --check` passed.

## Large scanned PDFs

The preview endpoint streams multipart uploads directly to disk (200,000,000 bytes
per PDF; 201,000,000 bytes including multipart fields). PDFs may contain up to 300
pages and 1,200,000 extracted Unicode characters / 20,000 speech turns. The Go API
and shipped Caddy configuration support this path; any external ingress must allow
at least 201 MB request bodies and sufficient time for uploads.

Migration `012_pdf_pages.sql` stores completed page text and OCR flags in PostgreSQL.
Restart recovery and owner-only `POST /api/pdf/previews/{id}/retry` reuse completed
pages. A failed page remains pending; no page is silently skipped. Retry preserves
the original source and progress. Expiring a preview cascades to its checkpoints.

`PDF_OCR_WORKERS=1` is the default; `2` enables two concurrent page processes within
the existing single-document worker. Each page has its own temporary directory and
2-minute deadline; the document deadline is 2 hours. Rendering uses grayscale,
300 DPI capped at 4000 pixels on the longest edge. Tesseract still uses `vie+eng`,
NFC normalization, and one OpenMP thread. Rendered images are deleted after each
page. Test representative scans before selecting two workers on the shared CPU.
Adaptive deskew/confidence-based reprocessing is not implemented in this version.

Long speech imports are divided server-side into recordings named `Phần i/n`,
with at most 20,000 characters and 250 turns per job. All parts and queue jobs are
created in one database transaction, preserving order and voice settings. Existing
4-hour / 200 MB per-audio limits still apply. The source preview is anchored to the
first part; its ID remains in every part's synthesis specification. The library
opens after a multi-part import; a single-part import opens its player as before.
The review form renders 20 turns per page to avoid thousands of active editors.

Validation includes a streamed 21 MB upload, a failed third page followed by a
resume that cannot re-extract page one, 60-page parallel ordering, and Unicode-safe
speech partitioning. These tests verify behavior, not real OCR throughput or scan
accuracy. Benchmark real Vietnamese scans before making throughput guarantees.

## Large-PDF deployment acceptance (2026-10-16)

Built and deployed `api` and `web`; API health is healthy and public HTTPS health
and library endpoints return HTTP 200. Verified migration `012_pdf_pages.sql` is
present in the running database. Kept `PDF_OCR_WORKERS=1` on the shared server.
The existing ingress permits uploads larger than the new API limit.

Uploaded a generated image-only, uncompressed 24,960,668-byte PDF through public
HTTPS using a temporary account/session. Upload returned HTTP 202; one page was
OCRed and a page checkpoint was persisted. The result exactly contained “Nam mô
Bổn Sư Thích Ca Mâu Ni Phật. Nguyện đem công đức này.” Time from upload start to
ready was 4.56 seconds for this synthetic single-page sample, not a book-throughput
benchmark. Anonymous source access returned HTTP 404. Removed the temporary
account, session, PDF, preview and checkpoint after verification.
