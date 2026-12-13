# Dharma · nghe và luyện tụng

Mobile-first app: SvelteKit 2 / Svelte 5 / Tailwind 4 + Go + PostgreSQL + a Python speech worker. Sample audio and original YouTube JSON3 are in `imports/aaaS89avDVU`.

## Deploy on the server

Compose uses the existing PostgreSQL container `posgres` and external Docker network `nginx_network`. It starts only `api`, `transcriber`, `tts`, and `web`, without publishing host ports. See [deployment setup](docs/deployment.md) for database provisioning and Nginx Proxy Manager configuration.

Configure `.env` from `.env.example`, provision the dedicated database, then run:

```sh
docker compose config --quiet
docker compose up -d --build
```

Open the HTTPS domain configured in Nginx Proxy Manager. Database schema and sample are installed on the first API start; subsequent starts preserve database content. Uploaded audio lives in `audio_uploads`; downloaded speech models live in `speech_models`. Optional private MinIO storage is available; see [MinIO setup](docs/minio.md).

## Run without Docker (explicit file preview)

```sh
cd be
go run ./cmd/server -file-mode -auto-ipa=false
```

In a second terminal:

```sh
cd fe
npm ci
npm run dev -- --port 5173
```

Open http://localhost:5173 or the Network URL printed by Vite on your phone. This mode does not use PostgreSQL. For a separately running PostgreSQL, set `DATABASE_URL` and omit `-file-mode`.

## Backend development with Air

Air rebuilds and restarts the API when Go, migration SQL, or JSON files in `be/` change:

```sh
cd be
make serve
# Equivalent: air -c .air.toml
```

Install Air if needed: `go install github.com/air-verse/air@v1.63.4`
(add `$(go env GOPATH)/bin` to your `PATH`). The development startup script loads `be/.env` as shell environment assignments
(for example, `DATABASE_URL='postgres://…'`). Values in this file override inherited
environment variables. Air watches this file and reloads the server when it changes.
The root `.env` remains for Docker Compose.
For host development, use database/S3 addresses reachable from your machine
instead of Docker service names. The API listens on `:8080` by default;
Vite already proxies `/api` to `http://localhost:8080`.

For a preview without PostgreSQL or eSpeak (requires the sample import JSON
and an empty `S3_ENDPOINT` in `be/.env`):

```sh
cd be
make serve ARGS="-file-mode -auto-ipa=false"
```

Build output lives in ignored `be/tmp/`. Production Docker builds are unchanged.

## Pages

- `/` opens `/library`. Legacy `/?recording={id}` links redirect to `/recordings/{id}`.
- `/library` lists recordings with search and status filters. **Nhập bài** opens a shared YouTube/MP3/PDF import dialog; successful upload opens the new recording's detail page.
- `/recordings/{id}` contains the player, transcript, IPA, processing status, and segment editor. **← Thư viện** returns to the library. Audio stops on leaving a recording; playback position and preferences remain scoped to that recording. Route changes create a fresh player instance, avoiding audio or selection state leaking between recordings.

## Behavior

- Tap a token to seek and play. Highlight uses audio time, including after seeking or changing speed.
- Choose “Chọn đoạn”, then first and last tokens (either direction). The default is continuous looping with a 0.5-second rest. Selection no longer opens settings automatically.
- Iconify Lucide icons are bundled locally and rendered on the server; no icon API requests. Settings use a separate native dialog with keyboard focus management, rather than expanding the fixed player. Advanced A–B and boundary edits are deferred.
- Pause during a rest pauses its countdown; resuming continues it. Seeking cancels looping.
- Position, speed, text size and selected range persist in local storage on this device.
- Settings include auto-scroll and readable text sizes. Auto-scroll follows the active word line, keeps it in the middle reading band between the sticky header and player, and looks ahead up to 0.4 seconds before line transitions. It pauses during manual scrolling, selection, rest intervals, settings, and transcript editing. Manual scrolling shows **Theo lời đang đọc** to resume. Reduced-motion preferences disable smooth movement. Fixed player accounts for mobile safe areas.
- Original JSON3 is preserved. `import.json` is normalized at load from legacy `words` to canonical `tokens`. Each token has absolute `startMs`/`endMs`, `endEstimated`, and optional `phonetic: {type,text}`. IDs are assigned deterministically.
- Word ending times are display estimates, not acoustic endpoints. Automatic captions and generated IPA need editorial review.

## Import a PDF and create local speech

Choose **Nhập bài → PDF → Audio**, select **Tiếng Việt** (default) or **Tiếng Anh**,
and upload a PDF. Text pages are extracted directly; scanned or unreadable pages
use local Tesseract OCR (`vie+eng` for Vietnamese). Extraction runs one document at
a time in a durable PostgreSQL queue. Progress is available by page; reopening
**Nhập bài** restores the latest unsubmitted PDF from the last seven days, including
after an API restart. Review edits in the browser are not saved until submitting.
Use **Xem PDF gốc** to compare the text with the source. Review accents, columns,
headers and page numbers before creating speech. Limits: 20 MB, 50 pages,
300 turns, 4,000 characters per turn and 60,000 characters total.

Choose a voice, speed and pause, use **Nghe thử đoạn đầu**, then **Tạo audio từ PDF**.
Vietnamese uses a private **VieNeu-TTS v3 Turbo** ONNX FP32 CPU container with
Mai Anh and Hải Đăng preset voices. The server's Xeon has AVX2 but no VNNI, so
INT8 is deliberately avoided. Defaults: three CPU threads, a three-CPU quota and
4 GiB RAM. Models download on first use into `tts_vi_models`; cached model assets
are reused. Document text is sent only to the private local synthesis service.

English keeps Kokoro-82M v1.0 INT8 and its existing six British/American voices.
Speaker labels `Woman:`, `Man:` and `Narrator:` select English voices and are not
spoken. Vietnamese text retains paragraph boundaries. A Vietnamese wav2vec2 CTC model
(`nguyenvulebinh/wav2vec2-base-vietnamese-250h`) aligns whitespace-separated words to
the synthesized audio, allowing word highlighting, seeking and looping. Long
paragraphs use bounded audio inference windows without adding audible cuts.
Words without acoustic anchors retain their source text and are explicitly marked
as estimated. Vietnamese alignment assets are cached in `speech_models`.
Vietnamese does not generate English IPA. English alignment and IPA behavior are
unchanged. Using **Sửa lời → Lưu & căn lại** later changes the words
displayed against the existing audio; that action does not resynthesize audio.

For recordings created from Text/PDF, open **Chỉnh lời → Sửa từ & tạo lại câu**.
Tap the incorrect word to select its sentence, edit the sentence, optionally choose
**Nghe thử câu đã sửa**, then **Tạo lại câu này**. Only that sentence is synthesized
with the original turn's voice and speed. Cuts use detected silence between
sentences, rather than word highlight endpoints, to remove the old word's audible
tail. If there is no safe pause, choose **Chọn cả đoạn** and edit the full turn.
FFmpeg joins it to the surrounding audio;
the containing turn is realigned, and later turns and word times shift by the
duration difference. Audio, transcript, duration and the MinIO asset pointer switch
in one database transaction after processing succeeds. Failures keep the current
recording playable and support retry. The reviewed source retains corrections for
later regeneration. MP3/YouTube imports and the sample do not support this operation.
Joining re-encodes the MP3; speech outside the chosen sentence is not synthesized.

Speech jobs checkpoint each turn, join 192 kbps MP3 with FFmpeg, and retain reviewed
text, language, voice settings and provenance. Failed speech jobs resume completed
turns. Audio follows existing local/MinIO storage settings. Original PDFs remain
in the persistent local `audio_uploads` volume, including when MinIO is enabled;
back up that volume to retain source documents. Unsubmitted previews expire after
seven days; imported source PDFs are retained. OCR scratch images and completed
speech WAV caches are removed. OCR failures can be retried by uploading again.

Apply with `docker compose up -d --build api transcriber tts-vi web`. See
[deployment and validation notes](docs/vietnamese-pdf.md).

## Import an MP3

Open `/library`, choose **Nhập bài → File MP3**, enter a title, drag an English MP3 into the drop area (or click it to choose a file), and choose **Tải lên & tạo lời**. Files must contain MP3 audio, be at most 200 MB and at most four hours long. The API verifies the actual audio with ffprobe. The page shows a progress bar and percentage while following the durable job through recognition, word alignment, and IPA generation; it can be closed and reopened from the library without stopping processing.

The `transcriber` container runs faster-whisper `small.en` on CPU/int8 for recognition and WhisperX's English wav2vec2 alignment for word times. It processes one job at a time. Only alignment is used from WhisperX, so diarization, pyannote and CUDA dependencies are omitted. Python, FFmpeg, eSpeak, and speech models run inside backend containers; no host installation is needed. Initial model downloads require internet and are cached in `speech_models`. Subsequent jobs reuse those downloads. Processing speed depends on audio length and CPU resources.

Configure the recognition model and CPU threads when starting Compose:

```sh
WHISPER_MODEL=small.en CPU_THREADS=2 docker compose up -d --build
```

In a ready recording, choose **Chỉnh lời**, then **Sửa lời** below a segment. **Nghe đoạn** previews its original audio interval. **Lưu & căn lại** queues an alignment job for the corrected text, generates missing IPA, and atomically replaces only that segment's tokens while preserving its ID and outer time boundaries. Unchanged words at the same token position retain existing pronunciation corrections. Selection/loop markers reset when a revised transcript arrives. Other segments and recordings remain unchanged. Word times without an acoustic alignment score, or whose intervals must be adjusted, carry `endEstimated: true`. The reading view shows one general timing note at the end of the recording; **Chỉnh lời** exposes a collapsible list of estimated token intervals for each affected segment.

Percentages are estimates weighted by processing stage: recognition uses processed audio time (5–70%), alignment uses WhisperX segment callbacks (70–90%), and IPA uses completed words (90–98%). Editing skips recognition and allocates 5–90% to alignment. Saving displays 99%; only the committed ready state displays 100%. Progress is stored in PostgreSQL and remains visible after reopening the page, including in the library. Model preparation has a separate message while its progress cannot be measured. Retrying or recovering an interrupted worker starts a new attempt at 0%.

Failed jobs show an error and a retry button. Existing playable text survives failed corrections. Worker restart recovers interrupted recognition/alignment jobs; API restart recovers interrupted IPA jobs. A PostgreSQL partial unique index prevents concurrent active tasks on one recording, and transcript revisions reject stale edits. Jobs, transcripts and audio survive container restarts. The sample import and original JSON3 are preserved. Sample playback uses a 192 kbps CBR MP3 to avoid VBR fast-seek offsets; the original audio is retained as `imports/aaaS89avDVU/audio.original-vbr.mp3`. Its playback URL includes a version query to refresh browser caches after this replacement.

API endpoints (same-origin through the SvelteKit proxy):

- `POST /api/recordings`: multipart `title` and `audio`; returns `recordingId` and `jobId` with HTTP 202.
- `GET /api/sutras`: library with recording IDs and processing status.
- `GET /api/recordings/{id}/job`: latest job's stage and error.
- `GET /api/recordings/{id}/transcript`: player data; HTTP 409 until first transcript is ready.
- `GET /api/recordings/{id}/audio`: audio with Range support.
- `PATCH /api/recordings/{id}/segments/{segmentId}`: JSON `{ "text": "corrected English" }`; returns HTTP 202.
- `POST /api/recordings/{id}/retry`: requeues the latest failed job.

File-only preview supports the sample player; upload/edit processing requires PostgreSQL and the Docker worker.

## Automatic subtitle IPA

The API container includes eSpeak NG. On a fresh database, it generates the sample’s British English IPA and stores it in PostgreSQL before serving requests. Existing named phonetics are reused, including manual corrections. Legacy recordings retain their unlabelled IPA until a named version is requested. Restarts reuse stored IPA. Token IDs, text, timing, and multiword token boundaries remain unchanged. Repeated identical token text is generated once per run.

```sh
docker compose up -d --build
```

No phonetics tool needs to be installed on the host. File preview with `-auto-ipa=false` above deliberately skips generation; use Docker to preview IPA.

The default pronunciation for new imports is British English. Use **Cài đặt nghe → Phiên âm IPA** to request American English or change a recording’s default. Changing the displayed voice does not overwrite stored IPA. IPA is a standard text-based pronunciation, not an acoustic transcription of the recording; homographs, proper names and Buddhist terminology need review. Missing eSpeak or generation errors stop startup with the affected token in the log, rather than silently saving partial results.

`imports/aaaS89avDVU/phonetic-overrides.json` contains a JSON map from words or phrases to reviewed IPA strings (without `/` delimiters). Matching ignores capitalization and outer punctuation. Add reviewed terms there before generation and restart the API with `docker compose restart api`, then use **Tạo lại IPA** for an existing automatic version. Edit reviewed pronunciations in `token_ipa.phonetic` with `source: "manual"` to preserve them when regenerating. This avoids overwriting editorial corrections. No unverified terminology overrides are supplied.

In **Cài đặt nghe**, **Hiển thị phiên âm IPA** controls the line below each token. It is on by default and saved on the current device. The original JSON3 and import file remain unchanged.

## Verification

```sh
cd fe
npm run check
npm test
npm run build
```

```sh
cd be
go test ./...
go vet ./...
```

Alignment normalization tests:

```sh
python3 -m unittest discover -s transcriber
```

PostgreSQL integration tests create and remove their own temporary schema. Set `TEST_DATABASE_URL` to a reachable test database and run `go test ./...` from `be`; these tests cover recording isolation, atomic segment edits, preserved IPA, concurrent jobs, and stale revisions.

## Current scope

One sample recording and automatic first-run import. YouTube import, English MP3 upload, durable background processing, multiple recordings, and segment text correction are supported. No authentication, offline audio downloads, or cross-device sync yet. Private MinIO storage is optional; see [MinIO setup](docs/minio.md). HTTP audio supports Range requests through the same-origin SvelteKit proxy.


### IPA accents per recording

New MP3 imports generate **only British English (`en-gb`) IPA**. American English (`en-us`) is generated only on request. In **Cài đặt nghe → Phiên âm IPA**, select **Anh–Anh** or **Anh–Mỹ**, then create the missing version or regenerate the selected version. Switch between completed versions immediately and use **Đặt mặc định cho bài** to save the default for that recording. Generating another accent does not change the recording default automatically (except the first named version for a legacy recording).

IPA tasks run in the API's durable PostgreSQL queue; they do not transcribe or align audio again. Results are saved atomically without changing transcript revision, word timings, playback or selected loop range. Regeneration keeps manual/unannotated corrections within their accent and replaces automatic IPA only. Editing transcript text generates its default accent only; unchanged words retain other-accent IPA, while incomplete versions must be generated again before selection.

Legacy IPA remains available without an inferred accent label. No bulk IPA generation runs during migration. A legacy recording gets an explicit default when its first named version completes. File-mode preview retains its existing IPA; per-recording generation and defaults require PostgreSQL mode.

API endpoints:
- `POST /api/recordings/{id}/ipa` with `{"voice":"en-gb"}` or `{"voice":"en-us"}` queues generation/regeneration.
- `PATCH /api/recordings/{id}/ipa/default` with the same body saves a completed accent as the recording default.
- Transcript responses include `defaultIpaVoice`, `ipaVoices`, `ipaEditable`, and each token's `phonetics` by voice. The existing `phonetic` field contains the default version (or unlabelled legacy IPA).


### Readable IPA display

**Cài đặt nghe → Cách hiển thị IPA** defaults to **IPA dễ đọc**; choose **IPA gốc** to see the exact stored output. This device preference is saved per recording and is independent of the recording’s British/American default. Existing IPA is rendered immediately without regenerating it.

The API adds a response-only `readable` field. Reviewed entries are keyed by word and accent, including *enlightenment* and *meditative*. For automatic American IPA, the locally bundled [CMU Pronouncing Dictionary](https://github.com/cmusphinx/cmudict) supplies the pronunciation when the word has a single entry. Multiple pronunciations, unknown words and British English fall back to the existing eSpeak display normalization where a reviewed entry is unavailable. Reviewed dictionary forms include syllable dots where the source supplies them. CMUdict does not supply syllable boundaries.

The fallback uses word-level alignment to resolve `ᵻ` and `ɾ` where possible. Original IPA, transcript text, timestamps and stored manual corrections are preserved. Existing automatic IPA is updated in **IPA dễ đọc** on the next transcript fetch without regenerating it.

CMUdict attribution, pinned version and full redistribution terms are in `be/internal/phonetics/data/README.md` and `be/internal/phonetics/data/CMUDICT-LICENSE`. The API Docker image includes the license at `/app/licenses/CMUDICT-LICENSE`.


Readable IPA stress follows the [Oxford pronunciation guide](https://www.oxfordlearnersdictionaries.com/about/english/pronunciation_english): stress marks precede syllable onsets, single-syllable words omit stress, and secondary stress after the primary is omitted. Examples: `rˈaɪt → raɪt`, `əbˈaʊt → əˈbaʊt`, `ɪmpˈɔːtənt → ɪmˈpɔːtənt`. A local syllable/onset normalizer retains the source's stressed vowel and accent; syllabic consonants and centring diphthongs are checked against the bundled lexicon. This is Oxford-style stress notation, not a complete Oxford pronunciation database; unusual names, compounds and pronunciation variants may still need editorial review. IPA gốc remains exact stored output. No regeneration or import-time synthesis is added.

## PWA and browser rendering

The app uses `ssr = false` in `fe/src/routes/+layout.ts`. The `/` redirect (including `?recording=…`) runs in the universal `+page.ts`. `adapter-static` exports the SPA with an `index.html` fallback. Caddy serves the build on port 3000 and proxies same-origin `/api/*` directly to the Go API; no Node runtime is used in production. For local Vite development, `/api/*` is proxied to `API_ORIGIN` (default `http://localhost:8080`). Absolute asset paths let one cached CSR shell open `/library`, `/recordings/{id}` and `/` directly while offline.

Production builds include `/manifest.webmanifest`, the generated PQ Dharma bodhi-leaf/play logo, 192/512 PNG launcher icons (including maskable), a 180px Apple icon and 32px favicon. Logo master: `fe/static/branding/pq-dharma-logo.png`. The exact built-in image_gen prompt and export provenance are in `docs/branding/logo-prompt.md`.

The service worker is registered manually by `PwaControls.svelte` in production secure contexts. It precaches the UI and its dependencies, then keeps successful library/transcript JSON responses (up to 60 transcripts) available offline. Processing/job state, MP3 media/Range requests, uploads and mutations always use the network. Offline UI explains the limits and disables operations that require a connection. On reconnect, live status resumes. The first worker activation refreshes page data to cache a recording opened before the worker gained control.

This PWA phase supports installation and reading previously opened words/IPA offline. **Full audio downloads and offline audio seeking are not implemented.** Initial access, import, transcription, IPA generation and audio playback require a connection. Browser storage can be evicted; these caches are not a backup of imported recordings.

Updates install in the background. The page compares its build version with the waiting worker before showing **Cập nhật & tải lại**. A freshly loaded page already on that build activates the matching worker silently, without a banner or reload; older pages keep the explicit update button. Legacy workers without version messaging use the uncached server version as a fallback. No update is advertised when its version cannot be established. There is no automatic reload during playback. Cache cleanup affects only PQ Dharma's own versioned shell caches, retaining the preceding bundle for other open tabs and preserving saved transcript data.

Use `docker compose up -d --build web` and open the configured HTTPS domain to test the production build. Compose does not publish port 3000 on the host. Service workers are intentionally disabled under `npm run dev`. For phones or a deployed domain, serve the app over HTTPS through your reverse proxy . HTTP on a LAN IP is not a secure context for service workers. Chrome/Edge expose installation in the app banner or browser menu; on iPhone/iPad use Safari → Share → Add to Home Screen.

Validation: `npm --prefix fe run check`, `npm --prefix fe test`, `npm --prefix fe run build`. Worker tests execute the real handlers with CacheStorage/network doubles to check offline deep links, fresh/saved JSON, Range/mutation bypass, deleted-record handling, and explicit update activation.

## Import from YouTube

In `/library`, choose **Nhập bài**, then **Link YouTube** or **File MP3** in the same dialog. Pasting a video URL automatically fills the title; you can edit it before import. Late metadata responses do not overwrite edits. If metadata is unavailable, enter a title manually.

`POST /api/youtube/preview` accepts `{ "url": "…" }` and returns a title and canonical URL. `POST /api/recordings/youtube` accepts `{ "url": "…", "title": "…" }` and queues the existing durable transcription pipeline. Only single YouTube watch, short-link, shorts and embed URLs are accepted; playlist parameters are ignored.

The worker uses yt-dlp with Deno/EJS, downloads one completed public video, and converts audio to 192 kbps CBR MP3. The final MP3 must be at most 200 MB and four hours. English author captions are preferred over automatic captions; missing/unusable captions fall back to Whisper recognition. Automatic rolling captions are deduplicated, then all text is aligned against the actual MP3 and enriched with British IPA. This imports English speech, not translations of other-language speech.

Original captions (`.captions.json3`) and source provenance (`.source.json`) live beside the audio in the upload volume. The player transcript JSON is exposed through the existing transcript endpoint. Completed MP3 downloads are reused on retry and restart. YouTube access restrictions and rate limits can still prevent a download; the job reports failure with the existing retry control. MP3 upload remains available.

Apply with `docker compose up -d --build api transcriber web`.

## Private MinIO storage

See [setup, migration, object layout, and operational checklist](docs/minio.md). With S3 enabled, audio and source assets live in MinIO; PostgreSQL remains the source for editable transcripts/IPA. The same-origin audio API preserves Range playback. Leave `S3_ENDPOINT` empty for local-only storage.

## Shared popup layout

Use `fe/src/lib/Popup.svelte` for modal dialogs. Supply `open`, `title`, and
`onrequestclose`; body content goes in the default snippet and actions in the
`footer` snippet. The header/footer remain outside the scrolling body. Keep form
fields in a form with a unique ID; submit buttons in the footer reference that ID
with `form={formId}` so Enter and native validation continue to work. Set `busy`
while saving to block dismissal. Put unsaved-change checks in `onrequestclose`.
The component handles Escape, native modal focus, viewport sizing, and the mobile
keyboard through `visualViewport`. Avoid separate scroll containers around it.

## Recording sharing roles

In **Chia sẻ**, owners select existing accounts, assign **Người xem** (default)
or **Người chỉnh sửa**, and save. Owners can change or remove grants at any time.
Viewers can listen and read. Editors can rename recordings, edit transcript segments,
generate/change IPA, and retry failed processing. Only owners can manage sharing,
change visibility, delete, or restore. Public links grant viewing only; explicit
editor grants still apply to signed-in recipients and appear under **Được chia sẻ**.
Existing grants migrate to `viewer` when the API starts.

`GET /api/recordings/{id}/access` returns `role`, `canEdit`, `canManageAccess`,
and `canDelete`; only owners receive the recipient list with each recipient's `role`.
Owners update access using `PATCH` with
`{"visibility":"shared","users":[{"userId":"…","role":"editor"}]}`.
The legacy `emails` payload remains supported and grants viewer access.

### Import pasted text or TXT

Choose **Nhập bài → Văn bản**, paste text or select a UTF-8 `.txt` file (up to
5 MB and 1,200,000 characters), then edit the content. **Kiểm tra văn bản** reports
speech chunks, audio parts, and skipped symbol-only lines. Recheck after editing.
Choose Vietnamese or English, one voice, speed, and pause length; listen to a short
preview, then create audio. Paragraph order and spelling are retained. Long text
is split into bounded jobs, and retries reuse synthesized chunks.

`POST /api/text/preview` accepts `text` and `skipSymbols`. Authenticated
`POST /api/recordings/text` additionally accepts `title`, `filename`, `language`,
`voices.narrator`, `speed`, and `gap`. It uses the existing durable TTS queue.
The confirmed full input is retained in the first part's job/source metadata;
all parts retain their exact spoken text.

Vietnamese narration offers eight voices: Thiền Tâm Đức, Thiện Minh, Ngọc Huyền,
Ngọc Linh, Mỹ Duyên, Đức Trí, Mai Anh, and Hải Đăng. New imports default to
Thiền Tâm Đức and a 0.15-second extra pause. Text and Vietnamese PDF extraction
keep paragraphs together (up to 4,000 characters). Longer paragraphs split only
at sentence-ending punctuation, including ellipses and closing quotes. A sentence
over 4,000 characters requires punctuation or a paragraph break before import. Existing recordings and queued jobs retain
their selected voices and pauses. Use **Nghe thử đoạn đầu** to compare voices.

### Regenerate saved TTS audio

In the library, choose **⋯ Quản lý → Tạo lại audio** for a text/PDF speech recording.
Review the saved text, choose a voice, speed and extra pause, and listen to a sample.
**Tạo bản audio mới** creates a separate private recording using current splitting
rules; the original stays available for comparison. Only the selected book part is
loaded. Multi-speaker PDFs retain their individual turns and voice assignments.
Owners and shared editors can load the source via
`GET /api/recordings/{id}/audio-source`; viewers cannot. MP3/YouTube imports without
a saved TTS source display an explanation instead of offering regeneration.
