package reportoutput

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestDisciplineLetterheadBundle(t *testing.T) {
	raw := []byte(`{"schemaVersion":2,"content":[{"type":"paragraph","attrs":{"style":"title","textAlign":"center","letterhead":true},"content":[{"type":"text","text":"示例学院"}]},{"type":"paragraph","attrs":{"style":"body","textAlign":"center"},"content":[{"type":"templateField","attrs":{"key":"discipline.issueNumber"}},{"type":"templateField","attrs":{"key":"discipline.authorityNumber"}},{"type":"templateField","attrs":{"key":"discipline.clauseReference"}}]},{"type":"paragraph","attrs":{"style":"body","textAlign":"left","letterhead":true,"border":"redRule"}}]}`)
	fields := map[string]string{"discipline.issueNumber": "示例〔2026〕1号", "discipline.authorityNumber": "示例规〔2025〕3号", "discipline.clauseReference": "第二章第三条"}
	now := time.Unix(0, 0)
	bundle, err := RenderDisciplineOutput(raw, fields, now, "both")
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil || len(z.File) != 2 {
		t.Fatal("invalid bundle", err)
	}
	for i, variant := range []string{"letterhead", "plain"} {
		data, err := RenderDisciplineOutput(raw, fields, now, variant)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"处分决定书（带红头版）.docx", "处分决定书（无红头版）.docx"}[i]; z.File[i].Name != want {
			t.Fatal(z.File[i].Name)
		}
		packaged, err := fs.ReadFile(z, z.File[i].Name)
		if err != nil || !bytes.Equal(packaged, data) {
			t.Fatal("single and bundled editions differ", err)
		}
		word, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		file, err := word.Open("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		contents, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		xml := string(contents)
		if !strings.Contains(xml, fields["discipline.authorityNumber"]) || !strings.Contains(xml, fields["discipline.clauseReference"]) || !strings.Contains(xml, fields["discipline.issueNumber"]) || strings.Contains(xml, "示例学院") != (i == 0) || strings.Contains(xml, "FF0000") != (i == 0) || strings.Count(xml, "<w:p>") != 3 {
			t.Fatal("unexpected rendered rows", xml)
		}
	}
	if _, err := RenderDisciplineOutput(raw, nil, now, "both"); err == nil {
		t.Fatal("exported incomplete pair")
	}
}

func TestDisciplineDocumentBasisRequiredWithoutPlaceholders(t *testing.T) {
	document := []byte(`{"schemaVersion":2,"content":[{"type":"paragraph","content":[{"type":"text","text":"示例"}]}]}`)
	preview := DocumentPreview{Document: document, Fields: map[string]string{"discipline.authorityNumber": "测试文号", "discipline.clauseReference": " "}}
	if err := preview.Fill(DocumentRequest{}, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if len(preview.Missing) != 2 || preview.Missing[0] != "discipline.clauseReference" || preview.Missing[1] != "discipline.issueNumber" {
		t.Fatalf("missing fields: %v", preview.Missing)
	}
	legacy := []byte(`{"schemaVersion":2,"content":[{"type":"paragraph","content":[{"type":"templateField","attrs":{"key":"discipline.clause"}}]}]}`)
	if err := ValidateDisciplineTemplate(legacy); err == nil {
		t.Fatal("retired clause accepted")
	}
}

func TestDisciplineTemplateSupportsFZXiaoBiaoSong(t *testing.T) {
	raw := []byte(`{"schemaVersion":2,"content":[{"type":"paragraph","attrs":{"style":"title","textAlign":"center"},"content":[{"type":"text","text":"处分决定书","marks":[{"type":"textStyle","attrs":{"fontFamily":"方正小标宋简体","fontSize":"22pt"}}]}]},{"type":"paragraph","attrs":{"style":"body","textAlign":"left"},"content":[{"type":"text","text":"正文","marks":[{"type":"textStyle","attrs":{"fontFamily":"仿宋_GB2312","fontSize":"16pt"}}]}]}]}`)
	if err := ValidateDisciplineTemplate(raw); err != nil {
		t.Fatalf("expected 方正小标宋简体 and 仿宋_GB2312 to be accepted: %v", err)
	}
	data, err := RenderDisciplineDocument(raw, map[string]string{}, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("render discipline document: %v", err)
	}
	word, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := word.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	contents, err := io.ReadAll(file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`<w:rFonts w:ascii="方正小标宋简体" w:eastAsia="方正小标宋简体"/>`,
		`<w:rFonts w:ascii="仿宋_GB2312" w:eastAsia="仿宋_GB2312"/>`,
	} {
		if !strings.Contains(string(contents), expected) {
			t.Fatalf("missing %s in document.xml: %s", expected, string(contents))
		}
	}
}
