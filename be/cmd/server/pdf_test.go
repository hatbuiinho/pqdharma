package main

import (
	"strings"
	"testing"
)

func TestParsePDFDialogueAcrossPages(t *testing.T) {
	turns := parsePDFTurns("Woman: Hello.\nMan:\u200b I would like\nsome information.\fWoman: Here it is.\n")
	if len(turns) != 3 || turns[1].Speaker != "man" || turns[1].Text != "I would like some information." || turns[2].Text != "Here it is." {
		t.Fatalf("unexpected turns: %+v", turns)
	}
	if len(parsePDFTurns("\n\f \u200b")) != 0 {
		t.Fatal("empty/scanned document should not create speech")
	}
	plain := parsePDFTurns("A simple text\ncontinues here.")
	if len(plain) != 1 || plain[0].Speaker != "narrator" || plain[0].Text != "A simple text continues here." {
		t.Fatalf("plain text: %+v", plain)
	}
}

func TestValidatePDFSpeech(t *testing.T) {
	valid := func() pdfImport {
		return pdfImport{Title: "Example", Turns: []pdfTurn{{Speaker: "woman", Text: "Hello."}}, Voices: map[string]string{"woman": "bf_emma"}, Speed: 1, Gap: .5}
	}
	input := valid()
	if err := validatePDFImport(&input); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*pdfImport){
		func(p *pdfImport) { p.Turns = nil },
		func(p *pdfImport) { p.Turns[0].Text = " " },
		func(p *pdfImport) { p.Turns[0].Text = strings.Repeat("x", 4001) },
		func(p *pdfImport) { p.Turns[0].Speaker = "unknown" },
		func(p *pdfImport) { p.Voices["woman"] = "unknown" },
		func(p *pdfImport) { p.Speed = 0 },
		func(p *pdfImport) { p.Gap = 3 },
	} {
		p := valid()
		change(&p)
		if validatePDFImport(&p) == nil {
			t.Fatalf("accepted invalid request: %+v", p)
		}
	}
}

func TestParseLongPDFProseWithoutLosingWords(t *testing.T) {
	text := strings.Repeat("A long sentence. ", 700)
	turns := parsePDFTurns(text)
	joined := []string{}
	for _, turn := range turns {
		if len([]rune(turn.Text)) > 3000 || turn.Speaker != "narrator" {
			t.Fatalf("invalid chunk: %+v", turn)
		}
		joined = append(joined, turn.Text)
	}
	if strings.Join(joined, " ") != strings.TrimSpace(text) {
		t.Fatal("chunking changed the text")
	}
}

func TestVietnamesePDFLanguageAndVoices(t *testing.T) {
	input := pdfImport{Title: "Kinh tiếng Việt", Language: "vi", Turns: []pdfTurn{{Speaker: "narrator", Text: "Nam mô Bổn Sư Thích Ca Mâu Ni Phật."}}, Voices: map[string]string{"narrator": "vi_mai_anh"}, Speed: 1}
	if err := validatePDFImport(&input); err != nil {
		t.Fatal(err)
	}
	input.Voices["narrator"] = "bf_emma"
	if validatePDFImport(&input) == nil {
		t.Fatal("Vietnamese text accepted English voice")
	}
	input.Language = "fr"
	if validatePDFImport(&input) == nil {
		t.Fatal("unsupported language accepted")
	}
}

func TestVietnamesePDFSentenceOrderAndOCRDetection(t *testing.T) {
	turns := parseVietnameseTurns([]string{"Nam mô Bổn Sư.\nThích Ca Mâu Ni Phật!", "Nguyện đem công đức này."})
	if len(turns) != 2 || turns[0].Text != "Nam mô Bổn Sư. Thích Ca Mâu Ni Phật!" || turns[1].Text != "Nguyện đem công đức này." {
		t.Fatalf("unexpected phrases: %+v", turns)
	}
	for _, turn := range turns {
		if turn.Speaker != "narrator" {
			t.Fatal("unexpected speaker")
		}
	}
	if !needsOCR("\f 12") || !needsOCR("ký tự lỗi \ufffd") || needsOCR("Nam mô Bổn Sư Thích Ca Mâu Ni Phật.") {
		t.Fatal("incorrect OCR selection")
	}
}

func TestSplitLargeVietnamesePDFSpeech(t *testing.T) {
	turns := make([]pdfTurn, 650)
	for i := range turns {
		turns[i] = pdfTurn{Speaker: "narrator", Text: strings.Repeat("ệ", 101)}
	}
	parts := splitPDFSpeech(turns)
	if len(parts) < 2 {
		t.Fatal("large document was not split")
	}
	count := 0
	for _, part := range parts {
		size := 0
		for _, turn := range part {
			size += len([]rune(turn.Text))
			if turn != turns[count] {
				t.Fatal("text or order changed")
			}
			count++
		}
		if size > 20000 || len(part) > 250 {
			t.Fatal("unbounded speech part")
		}
	}
	if count != len(turns) {
		t.Fatal("lost turns")
	}
}
