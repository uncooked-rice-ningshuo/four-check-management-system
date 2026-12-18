package reportoutput

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestDisciplineSealValidationAndRendering(t *testing.T) {
	raw := json.RawMessage(`{
		"type":"doc","schemaVersion":2,"orientation":"portrait",
		"content":[
			{"type":"paragraph","attrs":{"style":"body","textAlign":"left"},"content":[{"type":"text","text":"决定给予"},{"type":"templateField","attrs":{"key":"discipline.studentName"}},{"type":"text","text":"警告处分。"}]},
			{"type":"paragraph","attrs":{"style":"signature","textAlign":"right","seal":{"xMm":98,"yMm":-12,"sizeMm":42}},"content":[{"type":"text","text":"湖南科技大学计算机科学与工程学院学生工作领导小组"}]}
		]
	}`)

	if err := ValidateDisciplineTemplate(raw); err != nil {
		t.Fatalf("expected valid seal template, got %v", err)
	}
	if !HasDisciplineLetterhead(raw) {
		t.Fatalf("expected template with seal to report removable letterhead/seal")
	}

	fields := map[string]string{"discipline.studentName": "张三"}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	withSeal, err := RenderDisciplineOutput(raw, fields, now, "letterhead")
	if err != nil {
		t.Fatalf("render letterhead variant: %v", err)
	}
	if !zipHasPart(t, withSeal, "word/media/seal.png") {
		t.Fatalf("expected word/media/seal.png in letterhead output")
	}
	docXML := zipPartString(t, withSeal, "word/document.xml")
	if !strings.Contains(docXML, `wp:anchor`) || !strings.Contains(docXML, `r:embed="rId6"`) {
		t.Fatalf("expected seal anchor drawing in document.xml")
	}
	if !strings.Contains(docXML, `<wp:posOffset>3528000</wp:posOffset>`) || !strings.Contains(docXML, `<wp:posOffset>-432000</wp:posOffset>`) {
		t.Fatalf("expected EMU offsets in document.xml")
	}

	plain, err := RenderDisciplineOutput(raw, fields, now, "plain")
	if err != nil {
		t.Fatalf("render plain variant: %v", err)
	}
	if zipHasPart(t, plain, "word/media/seal.png") {
		t.Fatalf("expected plain output to omit word/media/seal.png")
	}
	if strings.Contains(zipPartString(t, plain, "word/document.xml"), `wp:anchor`) {
		t.Fatalf("expected plain output to omit seal anchor")
	}

	duplicate := json.RawMessage(`{
		"type":"doc","schemaVersion":2,"orientation":"portrait",
		"content":[
			{"type":"paragraph","attrs":{"style":"body","textAlign":"left","seal":{"xMm":10,"yMm":0,"sizeMm":42}},"content":[{"type":"text","text":"一"}]},
			{"type":"paragraph","attrs":{"style":"body","textAlign":"left","seal":{"xMm":20,"yMm":0,"sizeMm":42}},"content":[{"type":"text","text":"二"}]}
		]
	}`)
	if err := ValidateDisciplineTemplate(duplicate); err == nil {
		t.Fatalf("expected duplicate seals to be rejected")
	}
}

func zipHasPart(t *testing.T, data []byte, name string) bool {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	for _, f := range r.File {
		if f.Name == name {
			return true
		}
	}
	return false
}

func zipPartString(t *testing.T, data []byte, name string) string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open part %s: %v", name, err)
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read part %s: %v", name, err)
		}
		return string(b)
	}
	t.Fatalf("part %s not found", name)
	return ""
}

func TestSealPreviewRequiresSealedDocument(t *testing.T) {
	for _, raw := range []string{"", "null", `{"content":[{"type":"paragraph"}]}`, `{"content":[{"attrs":{"seal":{}}}]}`} {
		if DisciplineSealPreview(json.RawMessage(raw)) != "" {
			t.Fatal("unexpected seal disclosure")
		}
	}
	raw := json.RawMessage(`{"content":[{"type":"paragraph","attrs":{"seal":{"sizeMm":42,"xMm":100,"yMm":-10}}}]}`)
	if got := DisciplineSealPreview(raw); got == "" || got != TemplateSealPNG() {
		t.Fatal("missing seal in document preview")
	}
}
