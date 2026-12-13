package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Return only the selected recording's speech source. This matters for books
// split into parts: the first job can retain the entire book's reviewed input.
func regenerationDraft(spec pdfImport) (string, string) {
	singleVoice := true
	texts := make([]string, 0, len(spec.Turns))
	for _, turn := range spec.Turns {
		if turn.Speaker != "narrator" {
			singleVoice = false
		}
		texts = append(texts, turn.Text)
	}
	if !singleVoice {
		return "pdf", ""
	}
	if spec.ReviewedText != "" {
		turns, _, err := parseTextSpeech(spec.ReviewedText, spec.SkipSymbols)
		reviewed := []string{}
		for _, turn := range turns {
			reviewed = append(reviewed, turn.Text)
		}
		if err == nil && strings.Join(strings.Fields(strings.Join(reviewed, " ")), " ") == strings.Join(strings.Fields(strings.Join(texts, " ")), " ") {
			return "text", spec.ReviewedText
		}
	}
	// Earlier imports split by character count. Join incomplete fragments back
	// together while retaining completed paragraphs/sentences and speaker order.
	var text strings.Builder
	for i, part := range texts {
		if i > 0 {
			previous := []rune(strings.TrimSpace(texts[i-1]))
			complete := false
			for j := range previous {
				if speechSentenceEnd(previous, j) == len(previous) {
					complete = true
					break
				}
			}
			if complete {
				text.WriteByte('\n')
			} else {
				text.WriteByte(' ')
			}
		}
		text.WriteString(part)
	}
	return "text", text.String()
}

func registerAudioRegeneration(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("GET /api/recordings/{id}/audio-source", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var allowed bool
		err := db.QueryRow(r.Context(), `SELECT owner_id=$2 OR (visibility<>'private' AND EXISTS(SELECT 1 FROM recording_shares WHERE recording_id=r.id AND user_id=$2 AND role='editor')) FROM recordings r WHERE id=$1 AND deleted_at IS NULL`, id, currentUser(r).ID).Scan(&allowed)
		if err != nil || currentUser(r).ID == "" || !allowed {
			http.Error(w, "Bạn không có quyền tạo lại audio cho bài này", 403)
			return
		}
		var raw []byte
		var title, language string
		err = db.QueryRow(r.Context(), `SELECT j.payload->'pdfTts',r.title,s.language FROM recordings r JOIN sutras s ON s.id=r.sutra_id JOIN processing_jobs j ON j.recording_id=r.id WHERE r.id=$1 AND j.status='ready' AND j.payload ? 'pdfTts' ORDER BY j.created_at DESC LIMIT 1`, id).Scan(&raw, &title, &language)
		if err != nil {
			http.Error(w, "Chỉ hỗ trợ tạo lại audio cho bài nhập từ Văn bản hoặc PDF có nội dung đã lưu", 404)
			return
		}
		var spec pdfImport
		if json.Unmarshal(raw, &spec) != nil || len(spec.Turns) == 0 {
			http.Error(w, "Không đọc được văn bản đã lưu", 422)
			return
		}
		spec.Title, spec.Language = title, language
		spec.PreviewID, spec.Thumbnail = "", nil
		mode, text := regenerationDraft(spec)
		// Do not return another part's full-book source metadata in a part draft.
		spec.OriginalText, spec.ReviewedText, spec.Text = "", "", ""
		jsonResponse(w, 200, map[string]any{"mode": mode, "text": text, "spec": spec})
	})
}

// Keep source turns in sync so future whole-recording regeneration uses corrections.
func sentencePayload(ctx context.Context, db *pgxpool.Pool, id, segmentID, text string, first, last int) ([]byte, error) {
	if id == "sample" {
		return nil, fmt.Errorf("Bài mẫu không hỗ trợ thay audio")
	}
	t, err := readTranscript(ctx, db, id)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if err = db.QueryRow(ctx, `SELECT payload->'pdfTts' FROM processing_jobs WHERE recording_id=$1 AND status='ready' AND payload ? 'pdfTts' ORDER BY created_at DESC LIMIT 1`, id).Scan(&raw); err != nil {
		return nil, fmt.Errorf("Chỉ tạo lại câu cho bài nhập từ Văn bản hoặc PDF")
	}
	var spec pdfImport
	if json.Unmarshal(raw, &spec) != nil || len(spec.Turns) != len(t.Segments) {
		return nil, fmt.Errorf("Nội dung nguồn không khớp; hãy tạo bản audio mới")
	}
	spec.Language = t.Language
	for i, segment := range t.Segments {
		spec.Turns[i].Text = segment.Text
	}
	for i, segment := range t.Segments {
		if segment.ID != segmentID {
			continue
		}
		if first < 0 || last < first || last >= len(segment.Tokens) {
			return nil, fmt.Errorf("Câu được chọn không hợp lệ")
		}
		before, after := []string{}, []string{}
		for _, token := range segment.Tokens[:first] {
			before = append(before, token.Text)
		}
		for _, token := range segment.Tokens[last+1:] {
			after = append(after, token.Text)
		}
		updated := strings.TrimSpace(strings.Join(before, " ") + " " + strings.TrimSpace(text) + " " + strings.Join(after, " "))
		if len([]rune(updated)) > 4000 {
			return nil, fmt.Errorf("Đoạn sau khi sửa vượt quá 4.000 ký tự")
		}
		spec.Turns[i].Text = updated
		spec.ReviewedText = ""
		// Highlight timestamps are acoustic anchors, not safe edit points.
		// Give the worker the entire gap so it can cut in actual silence.
		left, right := segment.StartMs, segment.EndMs
		if first > 0 {
			left = segment.Tokens[first-1].EndMs
		}
		if last+1 < len(segment.Tokens) {
			right = segment.Tokens[last+1].StartMs
		}
		return json.Marshal(map[string]any{"resynthesize": true, "segmentId": segmentID, "text": updated, "replacementText": strings.TrimSpace(text), "replaceStartMs": segment.Tokens[first].StartMs, "replaceEndMs": segment.Tokens[last].EndMs, "cutLeftMs": left, "cutRightMs": right, "startsTurn": first == 0, "endsTurn": last == len(segment.Tokens)-1, "startMs": segment.StartMs, "endMs": segment.EndMs, "oldEndMs": segment.EndMs, "speaker": spec.Turns[i].Speaker, "pdfTts": spec})
	}
	return nil, fmt.Errorf("Không tìm thấy đoạn lời")
}
