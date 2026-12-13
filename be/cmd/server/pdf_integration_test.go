package main

import (
	"context"
	"dharma-player/internal/phonetics"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testPDFImport(t *testing.T, db *pgxpool.Pool) {
	mux := http.NewServeMux()
	registerPDFRoutes(mux, db, t.TempDir(), nil)
	body := `{"title":"PDF test","filename":"sample.pdf","turns":[{"speaker":"woman","text":"Hello."},{"speaker":"man","text":"Good afternoon."}],"voices":{"woman":"bf_emma","man":"bm_george"},"speed":1,"gap":0.5}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/recordings/pdf", strings.NewReader(body)))
	if w.Code != 202 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var ids map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &ids); err != nil {
		t.Fatal(err)
	}
	var text, speaker, voice, status string
	err := db.QueryRow(context.Background(), `SELECT payload->'pdfTts'->'turns'->0->>'text',payload->'pdfTts'->'turns'->1->>'speaker',payload->'pdfTts'->'voices'->>'man',status FROM processing_jobs WHERE id=$1`, ids["jobId"]).Scan(&text, &speaker, &voice, &status)
	if err != nil || text != "Hello." || speaker != "man" || voice != "bm_george" || status != "queued" {
		t.Fatalf("queue: %s %s %s %s %v", text, speaker, voice, status, err)
	}
	// Finish the test job so the shared integration suite has no unexpected queued work.
	if _, err := db.Exec(context.Background(), "UPDATE processing_jobs SET status='failed' WHERE id=$1", ids["jobId"]); err != nil {
		t.Fatal(err)
	}
}

func testVietnamesePDFImport(t *testing.T, db *pgxpool.Pool) {
	mux := http.NewServeMux()
	registerPDFRoutes(mux, db, t.TempDir(), nil)
	previewID := newID()
	if _, err := db.Exec(context.Background(), "INSERT INTO pdf_previews(id,owner_id,filename,language,status) VALUES($1,'','test.pdf','vi','ready')", previewID); err != nil {
		t.Fatal(err)
	}
	body := `{"previewId":"` + previewID + `","title":"Vietnamese PDF test","language":"vi","turns":[{"speaker":"narrator","text":"Nam mô Bổn Sư Thích Ca Mâu Ni Phật."}],"voices":{"narrator":"vi_mai_anh"},"speed":1,"gap":0.5}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/recordings/pdf", strings.NewReader(body)))
	if w.Code != 202 {
		t.Fatalf("create vi: %d %s", w.Code, w.Body.String())
	}
	var ids map[string]string
	json.Unmarshal(w.Body.Bytes(), &ids)
	var associated string
	if err := db.QueryRow(context.Background(), "SELECT recording_id FROM pdf_previews WHERE id=$1", previewID).Scan(&associated); err != nil || associated != ids["recordingId"] {
		t.Fatalf("source not associated atomically: %s %v", associated, err)
	}
	text := "Nam mô Bổn Sư Thích Ca Mâu Ni Phật."
	tokens := []map[string]any{}
	for i, word := range strings.Fields(text) {
		tokens = append(tokens, map[string]any{"text": word, "startMs": i * 400, "endMs": (i + 1) * 400, "endEstimated": false})
	}
	result, _ := json.Marshal([]map[string]any{{"text": text, "startMs": 0, "endMs": 4000, "tokens": tokens}})
	generator := phonetics.Generator{Run: func(context.Context, string, string) (string, error) {
		t.Fatal("Vietnamese must not invoke English IPA")
		return "", nil
	}}
	if err := finishJob(context.Background(), db, generator, ids["recordingId"], ids["jobId"], "transcribe", result, nil, 0); err != nil {
		t.Fatal(err)
	}
	transcript, err := readTranscript(context.Background(), db, ids["recordingId"])
	if err != nil || transcript.Language != "vi" || transcript.IPAEditable || len(transcript.IPAVoices) > 0 || transcript.DefaultIPAVoice != "" || len(transcript.Segments) != 1 || len(transcript.Segments[0].Tokens) != 9 {
		t.Fatalf("vi transcript: %+v %v", transcript, err)
	}
}
