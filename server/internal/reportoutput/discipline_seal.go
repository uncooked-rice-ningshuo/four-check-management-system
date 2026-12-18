package reportoutput

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

//go:embed assets/discipline_seal.png
var disciplineSealPNG []byte

// TemplateSealPNG supplies artwork to authorized discipline template editors.
func TemplateSealPNG() string { return sealPreviewPNG }

// DisciplineSealPreview omits the artwork for unsealed and invalid documents.
func DisciplineSealPreview(document json.RawMessage) string {
	var parsed IntroductionDocument
	if json.Unmarshal(document, &parsed) != nil {
		return ""
	}
	for _, paragraph := range parsed.Content {
		if paragraph.Attrs.Seal != nil && paragraph.Attrs.Seal.valid() {
			return sealPreviewPNG
		}
	}
	return ""
}

var sealPreviewPNG = base64.StdEncoding.EncodeToString(disciplineSealPNG)

const (
	sealImageRelID = "rId6"
	emuPerMM       = 36000
)

// DisciplineSeal anchors the embedded official seal image to a discipline paragraph.
// XMm is measured from the body column left margin; YMm is measured from the anchored paragraph top.
type DisciplineSeal struct {
	XMm    int `json:"xMm"`
	YMm    int `json:"yMm"`
	SizeMm int `json:"sizeMm"`
}

func (s *DisciplineSeal) valid() bool {
	if s == nil {
		return true
	}
	return s.SizeMm >= 20 && s.SizeMm <= 80 && s.XMm >= -50 && s.XMm <= 210 && s.YMm >= -280 && s.YMm <= 280
}

func hasDisciplineSeal(doc IntroductionDocument) bool {
	for _, p := range doc.Content {
		if p.Attrs.Seal != nil {
			return true
		}
	}
	return false
}

func disciplineSealDrawingXML(seal *DisciplineSeal) string {
	if seal == nil {
		return ""
	}
	size := seal.SizeMm * emuPerMM
	posX := seal.XMm * emuPerMM
	posY := seal.YMm * emuPerMM
	return fmt.Sprintf(
		`<w:r><w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="251658240" behindDoc="1" locked="0" layoutInCell="1" allowOverlap="1">`+
			`<wp:simplePos x="0" y="0"/>`+
			`<wp:positionH relativeFrom="column"><wp:posOffset>%d</wp:posOffset></wp:positionH>`+
			`<wp:positionV relativeFrom="paragraph"><wp:posOffset>%d</wp:posOffset></wp:positionV>`+
			`<wp:extent cx="%d" cy="%d"/>`+
			`<wp:effectExtent l="0" t="0" r="0" b="0"/>`+
			`<wp:wrapNone/>`+
			`<wp:docPr id="1" name="电子公章"/>`+
			`<wp:cNvGraphicFramePr><a:graphicFrameLocks xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" noChangeAspect="1"/></wp:cNvGraphicFramePr>`+
			`<a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
			`<pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
			`<pic:nvPicPr><pic:cNvPr id="1" name="discipline_seal.png"/><pic:cNvPicPr/></pic:nvPicPr>`+
			`<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
			`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>`+
			`</pic:pic></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`,
		posX, posY, size, size, sealImageRelID, size, size,
	)
}
