package main

import (
	"bytes"
	"dharma-player/internal/objectstore"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type pdfTurn struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}
type pdfImport struct {
	ReviewedText string            `json:"reviewedText,omitempty"`
	Origin       string            `json:"origin,omitempty"`
	OriginalText string            `json:"originalText,omitempty"`
	Text         string            `json:"text,omitempty"`
	SkipSymbols  bool              `json:"skipSymbols,omitempty"`
	Language     string            `json:"language"`
	PreviewID    string            `json:"previewId,omitempty"`
	Thumbnail    []byte            `json:"thumbnail,omitempty"`
	Title        string            `json:"title"`
	Filename     string            `json:"filename"`
	Turns        []pdfTurn         `json:"turns"`
	Voices       map[string]string `json:"voices"`
	Speed        float64           `json:"speed"`
	Gap          float64           `json:"gap"`
}

var speakerLine = regexp.MustCompile(`(?i)^(woman|man|narrator)\s*:\s*(.*)$`)
var vietnameseVoices = map[string]bool{"vi_thien_tam_duc": true, "vi_thien_minh": true, "vi_ngoc_huyen": true, "vi_ngoc_linh": true, "vi_my_duyen": true, "vi_duc_tri": true, "vi_mai_anh": true, "vi_hai_dang": true}

var pdfVoices = map[string]bool{"bf_emma": true, "bf_isabella": true, "bm_george": true, "bm_lewis": true, "af_heart": true, "am_michael": true}

func parsePDFTurns(text string) []pdfTurn {
	text = strings.NewReplacer("\u200b", "", "\ufeff", "", "\r", "", "\f", "\n").Replace(text)
	turns := []pdfTurn{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			continue
		}
		if match := speakerLine.FindStringSubmatch(line); match != nil {
			turns = append(turns, pdfTurn{Speaker: strings.ToLower(match[1]), Text: match[2]})
		} else if len(turns) > 0 {
			turns[len(turns)-1].Text += " " + line
		} else {
			turns = append(turns, pdfTurn{Speaker: "narrator", Text: line})
		}
	}
	// Split long prose into editable, bounded synthesis turns without losing words.
	chunks := []pdfTurn{}
	for _, turn := range turns {
		runes := []rune(turn.Text)
		for len(runes) > 3000 {
			cut := 3000
			for i := 2999; i > 1500; i-- {
				if runes[i] == ' ' {
					cut = i
					break
				}
			}
			chunks = append(chunks, pdfTurn{Speaker: turn.Speaker, Text: strings.TrimSpace(string(runes[:cut]))})
			runes = runes[cut:]
		}
		chunks = append(chunks, pdfTurn{Speaker: turn.Speaker, Text: strings.TrimSpace(string(runes))})
	}
	return chunks
}

func validatePDFImport(input *pdfImport) error {
	if input.Language == "" {
		input.Language = "en"
	}
	if input.Language != "en" && input.Language != "vi" {
		return fmt.Errorf("Ngôn ngữ không hợp lệ")
	}
	if len(input.Thumbnail) > 250000 {
		return fmt.Errorf("Ảnh bìa quá lớn")
	}
	if len(input.Thumbnail) > 0 {
		config, err := jpeg.DecodeConfig(bytes.NewReader(input.Thumbnail))
		if err != nil || config.Width > 1280 || config.Height > 1280 {
			return fmt.Errorf("Ảnh bìa không hợp lệ")
		}
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || len([]rune(input.Title)) > 200 {
		return fmt.Errorf("Tên bài cần từ 1 đến 200 ký tự")
	}
	if len(input.Turns) == 0 || len(input.Turns) > 20000 {
		return fmt.Errorf("Cần từ 1 đến 20.000 lượt đọc")
	}
	if input.Speed < .75 || input.Speed > 1.25 || input.Gap < 0 || input.Gap > 2 {
		return fmt.Errorf("Tốc độ từ 0.75 đến 1.25; khoảng nghỉ từ 0 đến 2 giây")
	}
	total := 0
	for i := range input.Turns {
		turn := &input.Turns[i]
		turn.Text = strings.TrimSpace(turn.Text)
		if turn.Speaker != "woman" && turn.Speaker != "man" && turn.Speaker != "narrator" {
			return fmt.Errorf("Người nói không hợp lệ")
		}
		n := len([]rune(turn.Text))
		total += n
		if n == 0 || n > 4000 {
			return fmt.Errorf("Mỗi lượt đọc cần từ 1 đến 4000 ký tự")
		}
		voice := input.Voices[turn.Speaker]
		if (input.Language == "vi" && !vietnameseVoices[voice]) || (input.Language == "en" && !pdfVoices[voice]) {
			return fmt.Errorf("Hãy chọn giọng cho từng người nói")
		}
	}
	if total > 1_200_000 {
		return fmt.Errorf("Nội dung tối đa 1.200.000 ký tự")
	}
	return nil
}

// Bound each audio job independently of the size of the uploaded document.
func splitPDFSpeech(turns []pdfTurn) [][]pdfTurn {
	parts := [][]pdfTurn{}
	current := []pdfTurn{}
	size := 0
	for _, turn := range turns {
		n := len([]rune(turn.Text))
		if len(current) > 0 && (size+n > 20000 || len(current) >= 250) {
			parts = append(parts, current)
			current, size = nil, 0
		}
		current = append(current, turn)
		size += n
	}
	if len(current) > 0 {
		parts = append(parts, current)
	}
	return parts
}

func registerPDFRoutes(mux *http.ServeMux, db *pgxpool.Pool, dir string, store *objectstore.Store) {
	registerPDFPreviewRoutes(mux, db, dir)
	registerPDFSpeechPreview(mux)
	registerTextPreview(mux)
	registerAudioRegeneration(mux, db)
	importSpeech := func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		var input pdfImport
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			http.Error(w, "Dữ liệu nhập bài không hợp lệ", 400)
			return
		}
		if r.URL.Path == "/api/recordings/text" {
			turns, _, err := parseTextSpeech(input.Text, input.SkipSymbols)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if input.OriginalText == "" {
				input.OriginalText = input.Text
			}
			if len([]rune(input.OriginalText)) > 1_200_000 || strings.ContainsRune(input.OriginalText, '\x00') {
				http.Error(w, "Văn bản gốc không hợp lệ hoặc quá dài", 400)
				return
			}
			input.Origin, input.ReviewedText = "text_tts", input.Text
			input.Text, input.PreviewID, input.Thumbnail = "", "", nil
			input.Turns = turns
			input.Voices = map[string]string{"narrator": input.Voices["narrator"]}
		} else {
			input.Origin, input.OriginalText, input.ReviewedText, input.Text = "", "", "", ""
		}
		if err := validatePDFImport(&input); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if input.PreviewID != "" {
			var language string
			if err := db.QueryRow(r.Context(), "SELECT language FROM pdf_previews WHERE id=$1 AND owner_id=$2 AND status='ready'", input.PreviewID, currentUser(r).ID).Scan(&language); err != nil || language != input.Language {
				http.Error(w, "Bản PDF không hợp lệ; hãy tải lại", 400)
				return
			}
		}
		thumbnail := input.Thumbnail
		input.Thumbnail = nil
		parts := splitPDFSpeech(input.Turns)
		ids, jobIDs := []string{}, []string{}
		tx, err := db.Begin(r.Context())
		if err != nil {
			http.Error(w, "Không lưu được bài", 500)
			return
		}
		defer tx.Rollback(r.Context())
		for index, turns := range parts {
			id, jobID := newID(), newID()
			ids, jobIDs = append(ids, id), append(jobIDs, jobID)
			part := input
			part.Turns = turns
			if index > 0 {
				part.OriginalText, part.ReviewedText = "", ""
			}
			if len(parts) > 1 {
				part.Title = string([]rune(input.Title)[:min(len([]rune(input.Title)), 175)]) + fmt.Sprintf(" · Phần %d/%d", index+1, len(parts))
			}
			payload, e := json.Marshal(map[string]any{"pdfTts": part})
			if e != nil {
				err = e
				break
			}
			if _, err = tx.Exec(r.Context(), "INSERT INTO sutras VALUES($1,$2,$3)", id, part.Title, part.Language); err == nil {
				_, err = tx.Exec(r.Context(), "INSERT INTO recordings(id,sutra_id,title,audio_file,source_url,status) VALUES($1,$1,$2,$3,'','processing')", id, part.Title, id+".mp3")
			}
			if err == nil && currentUser(r).ID != "" {
				_, err = tx.Exec(r.Context(), "UPDATE recordings SET owner_id=$2 WHERE id=$1", id, currentUser(r).ID)
			}

			if err == nil {
				_, err = tx.Exec(r.Context(), "INSERT INTO processing_jobs(id,recording_id,kind,status,payload) VALUES($1,$2,'transcribe','queued',$3)", jobID, id, payload)
			}

			if err == nil && part.PreviewID != "" && index == 0 {
				// Associate the source atomically so expiry cannot remove an imported PDF.
				tag, e := tx.Exec(r.Context(), "UPDATE pdf_previews SET recording_id=$2 WHERE id=$1 AND owner_id=$3 AND language=$4 AND status='ready'", part.PreviewID, id, currentUser(r).ID, part.Language)
				err = e
				if err == nil && tag.RowsAffected() != 1 {
					err = fmt.Errorf("Bản PDF đã hết hạn; hãy tải lại")
				}
			}
			if err != nil {
				break
			}
		}

		if err == nil {
			err = tx.Commit(r.Context())
		}
		if err != nil {
			log.Print(err)
			http.Error(w, "Không lưu được bài đọc", 500)
			return
		}
		for _, id := range ids {
			if len(thumbnail) > 0 {
				path := filepath.Join(dir, id+".thumbnail.jpg")
				if err := os.WriteFile(path, thumbnail, 0640); err != nil {
					log.Printf("PDF thumbnail: %v", err)
				} else if store != nil {
					if err := uploadAsset(r.Context(), db, store, id, "thumbnails", path, "image/jpeg", ".jpg"); err != nil {
						log.Printf("PDF thumbnail upload will be retried: %v", err)
					}
				}
			}
		}
		response := map[string]any{"recordingId": ids[0], "jobId": jobIDs[0]}
		if len(ids) > 1 {
			response["recordingIds"] = ids
		}
		jsonResponse(w, 202, response)
	}
	mux.HandleFunc("POST /api/recordings/pdf", importSpeech)
	mux.HandleFunc("POST /api/recordings/text", importSpeech)
}
