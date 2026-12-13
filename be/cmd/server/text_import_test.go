package main

import (
	"strings"
	"testing"
)

func TestTextSpeechPreservesParagraphsAndUnicode(t *testing.T) {
	text := "\ufeffNam mô Phật.\r\n\r\nĐây là đoạn hai! Câu tiếp theo.\n_—\n218"
	turns, skipped, err := parseTextSpeech(text, true)
	if err != nil || skipped != 1 || len(turns) != 3 {
		t.Fatalf("%+v %d %v", turns, skipped, err)
	}
	for i, expected := range []string{"Nam mô Phật.", "Đây là đoạn hai! Câu tiếp theo.", "218"} {
		if turns[i].Text != expected || turns[i].Speaker != "narrator" {
			t.Fatalf("lost text: %+v", turns)
		}
	}
}

func TestTextSpeechLongParagraphSplitsOnlyAtSentenceEnd(t *testing.T) {
	sentence := strings.Repeat("nội dung ", 60) + `kết thúc…"`
	text := strings.Join([]string{sentence, sentence, sentence, sentence, sentence, sentence, sentence, sentence}, " ")
	turns, _, err := parseTextSpeech(text, true)
	if err != nil || len(turns) < 2 {
		t.Fatalf("%+v %v", turns, err)
	}
	chunks := []string{}
	for _, turn := range turns {
		if len([]rune(turn.Text)) > 4000 || !strings.HasSuffix(turn.Text, "…\"") {
			t.Fatal("cut inside a sentence")
		}
		chunks = append(chunks, turn.Text)
	}
	if strings.Join(chunks, " ") != text {
		t.Fatal("text lost")
	}
	if _, _, err := parseTextSpeech(strings.Repeat("ệ", 4001), true); err == nil {
		t.Fatal("oversize sentence silently cut")
	}
}

func TestTextSpeechValidation(t *testing.T) {
	for _, text := range []string{"", " \n", "_—", "abc\x00def", string([]byte{0xff}), strings.Repeat("a", 1200001)} {
		if _, _, err := parseTextSpeech(text, true); err == nil {
			t.Fatalf("accepted invalid text (%d bytes)", len(text))
		}
	}
	turns, skipped, err := parseTextSpeech("_—\nNội dung", false)
	if err != nil || skipped != 0 || len(turns) != 2 || turns[0].Text != "_—" {
		t.Fatal("skip preference ignored")
	}
}

func TestNaturalSpeechKeepsSentenceContextAndParagraphOrder(t *testing.T) {
	text := "Nam mô Phật. Nguyện một ngày an lành!\nĐây là đoạn tiếp theo."
	turns, _, err := parseTextSpeech(text, true)
	if err != nil || len(turns) != 2 || turns[0].Text != "Nam mô Phật. Nguyện một ngày an lành!" || turns[1].Text != "Đây là đoạn tiếp theo." {
		t.Fatalf("context or paragraph order changed: %+v %v", turns, err)
	}
	long := strings.Repeat("Một câu đọc đủ dài. ", 50)
	chunks := naturalSpeechChunks(long)
	if strings.Join(chunks, " ") != strings.TrimSpace(long) {
		t.Fatal("lost sentence text")
	}
	for _, chunk := range chunks {
		if len(chunks) != 1 || !strings.HasSuffix(chunk, ".") {
			t.Fatalf("split mid-sentence: %q", chunk)
		}
	}
}

func TestVietnameseNarrationVoices(t *testing.T) {
	for _, voice := range []string{"vi_thien_tam_duc", "vi_thien_minh", "vi_ngoc_huyen", "vi_ngoc_linh", "vi_my_duyen", "vi_duc_tri", "vi_mai_anh", "vi_hai_dang"} {
		input := pdfImport{Title: "Giọng đọc", Language: "vi", Turns: []pdfTurn{{Speaker: "narrator", Text: "Nam mô Phật."}}, Voices: map[string]string{"narrator": voice}, Speed: 1, Gap: .15}
		if err := validatePDFImport(&input); err != nil {
			t.Fatalf("voice %s: %v", voice, err)
		}
		input.Language = "en"
		if validatePDFImport(&input) == nil {
			t.Fatal("Vietnamese voice accepted for English")
		}
	}
	input := pdfImport{Title: "Invalid", Language: "vi", Turns: []pdfTurn{{Speaker: "narrator", Text: "Nam mô Phật."}}, Voices: map[string]string{"narrator": "vi_unknown"}, Speed: 1}
	if validatePDFImport(&input) == nil {
		t.Fatal("unknown voice accepted")
	}
}

func TestSpeechSentenceEndPunctuation(t *testing.T) {
	for _, ending := range []string{".", "...", "…", "?", "!", "?!", ".\"", "?”", "!)"} {
		text := []rune("Kết thúc" + ending + " Câu sau")
		end := speechSentenceEnd(text, len([]rune("Kết thúc")))
		if end != len([]rune("Kết thúc"+ending)) {
			t.Fatalf("wrong end for %q: %d", ending, end)
		}
	}
	for _, text := range []string{"Giá 3.14 đồng", "Mệnh đề; còn tiếp", "TS. Nguyễn"} {
		runes := []rune(text)
		for i, r := range runes {
			if r == '.' || r == ';' {
				if speechSentenceEnd(runes, i) != 0 {
					t.Fatalf("false ending in %q", text)
				}
			}
		}
	}
}

func TestSpeechPreviewDoesNotCutOffLongSentences(t *testing.T) {
	sentence := strings.Repeat("nội dung ", 40) + "kết thúc…"
	if got := speechPreviewText(sentence + " Câu sau."); got != sentence {
		t.Fatalf("preview cut inside long sentence: %q", got)
	}
	text := "Câu đầu hoàn chỉnh. " + sentence
	if got := speechPreviewText(text); got != "Câu đầu hoàn chỉnh." {
		t.Fatalf("preview includes incomplete next sentence: %q", got)
	}
	noPunctuation := strings.Repeat("nội dung ", 40)
	if speechPreviewText(noPunctuation) != noPunctuation {
		t.Fatal("preview truncated unpunctuated paragraph")
	}
}
