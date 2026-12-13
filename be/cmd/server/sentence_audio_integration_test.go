package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dharma-player/internal/core"
	"dharma-player/internal/phonetics"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testSentenceAudio(t *testing.T, db *pgxpool.Pool) {
	ctx := context.Background()
	id := newID()
	if _, err := db.Exec(ctx, "INSERT INTO sutras VALUES($1,'Sentence test','vi')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO recordings(id,sutra_id,title,audio_file,source_url,status,duration_ms) VALUES($1,$1,'Sentence test','original.mp3','','ready',4000)", id); err != nil {
		t.Fatal(err)
	}
	spec := pdfImport{Language: "vi", Turns: []pdfTurn{{"narrator", "Một câu. Hai câu."}, {"narrator", "Ba."}}, Voices: map[string]string{"narrator": "vi_hai_dang"}, Speed: 1, Gap: .5}
	source, _ := json.Marshal(map[string]any{"pdfTts": spec})
	initial := []core.Segment{{StartMs: 0, EndMs: 3000, Text: "Một câu. Hai câu.", Tokens: []core.Token{{Text: "Một", StartMs: 0, EndMs: 500}, {Text: "câu.", StartMs: 500, EndMs: 1000}, {Text: "Hai", StartMs: 1100, EndMs: 1500}, {Text: "câu.", StartMs: 1500, EndMs: 3000}}}, {StartMs: 3500, EndMs: 4000, Text: "Ba.", Tokens: []core.Token{{Text: "Ba.", StartMs: 3500, EndMs: 4000}}}}
	result, _ := json.Marshal(initial)
	sourceJob := newID()
	if _, err := db.Exec(ctx, "INSERT INTO processing_jobs(id,recording_id,kind,status,payload) VALUES($1,$2,'transcribe','aligned',$3)", sourceJob, id, source); err != nil {
		t.Fatal(err)
	}
	if err := finishJob(ctx, db, phonetics.Generator{}, id, sourceJob, "transcribe", result, source, 0); err != nil {
		t.Fatal(err)
	}
	before, _ := readTranscript(ctx, db, id)
	sid := before.Segments[0].ID
	mux := http.NewServeMux()
	registerImportRoutes(mux, db, t.TempDir())
	request := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("PATCH", "/api/recordings/"+id+"/segments/"+sid, strings.NewReader(body)))
		return w
	}
	for _, body := range []string{`{"text":"Sửa.","resynthesize":true}`, `{"text":"Sửa.","resynthesize":true,"revision":0}`, `{"text":"Sửa.","resynthesize":true,"revision":1,"lastToken":99}`} {
		if w := request(body); w.Code < 400 {
			t.Fatalf("invalid request accepted: %s", body)
		}
	}
	w := request(`{"text":"Câu mới.","resynthesize":true,"revision":1,"firstToken":0,"lastToken":1}`)
	if w.Code != 202 {
		t.Fatalf("queue: %d %s", w.Code, w.Body.String())
	}
	var response map[string]string
	json.Unmarshal(w.Body.Bytes(), &response)
	jobID := response["jobId"]
	var payload []byte
	if err := db.QueryRow(ctx, "SELECT payload FROM processing_jobs WHERE id=$1", jobID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	json.Unmarshal(payload, &p)
	if p["text"] != "Câu mới. Hai câu." || p["replaceEndMs"] != float64(1000) || p["cutRightMs"] != float64(1100) || p["startsTurn"] != true {
		t.Fatalf("bad payload: %s", payload)
	}
	live, _ := readTranscript(ctx, db, id)
	if live.Revision != 1 || live.Segments[0].Text != before.Segments[0].Text {
		t.Fatal("queued edit changed live transcript")
	}
	p["audioFile"] = "replacement.mp3"
	p["durationMs"] = 4500
	p["audioAsset"] = map[string]any{"object_key": "test/replacement.mp3", "content_type": "audio/mpeg", "size_bytes": 123, "sha256": "checksum"}
	payload, _ = json.Marshal(p)
	replacement := []core.Segment{{StartMs: 0, EndMs: 3500, Text: "Câu mới. Hai câu.", Tokens: []core.Token{{Text: "Câu", StartMs: 0, EndMs: 500}, {Text: "mới.", StartMs: 500, EndMs: 1500}, {Text: "Hai", StartMs: 1600, EndMs: 2000}, {Text: "câu.", StartMs: 2000, EndMs: 3500}}}}
	result, _ = json.Marshal(replacement)
	// A stale completion must roll back both audio and transcript.
	if err := finishJob(ctx, db, phonetics.Generator{}, id, jobID, "edit", result, payload, 0); err == nil {
		t.Fatal("stale replacement accepted")
	}
	var file string
	db.QueryRow(ctx, "SELECT audio_file FROM recordings WHERE id=$1", id).Scan(&file)
	if file != "original.mp3" {
		t.Fatal("failed replacement changed audio")
	}
	if err := finishJob(ctx, db, phonetics.Generator{}, id, jobID, "edit", result, payload, 1); err != nil {
		t.Fatal(err)
	}
	after, _ := readTranscript(ctx, db, id)
	if after.Revision != 2 || after.Segments[0].EndMs != 3500 || after.Segments[1].StartMs != 4000 || after.Segments[1].Tokens[0].StartMs != 4000 || after.Segments[1].ID != before.Segments[1].ID {
		t.Fatalf("incorrect shifted transcript: %+v", after)
	}
	var duration int
	db.QueryRow(ctx, "SELECT audio_file,duration_ms FROM recordings WHERE id=$1", id).Scan(&file, &duration)
	if file != "replacement.mp3" || duration != 4500 {
		t.Fatal("audio pointer/duration not committed")
	}
	var key string
	db.QueryRow(ctx, "SELECT object_key FROM recording_assets WHERE recording_id=$1 AND kind='audio'", id).Scan(&key)
	if key != "test/replacement.mp3" {
		t.Fatal("asset pointer not committed")
	}
	// Real workers retain the updated source payload for the next correction.
	db.Exec(ctx, "UPDATE processing_jobs SET payload=$2 WHERE id=$1", jobID, payload)
	next, err := sentencePayload(ctx, db, id, sid, "Khác.", 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(next, &p)
	if p["text"] != "Câu mới. Khác." {
		t.Fatalf("successive correction lost prior edit: %s", next)
	}
}
