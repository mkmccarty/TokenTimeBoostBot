package boost

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
)

func TestTableImageUnescapesDiscordMarkdown(t *testing.T) {
	lf := loadContractReportFont(24.0)
	fallback := loadEmojiFallbackFont(21.0)

	escapedWidth := measureRuneString(lf, fallback, `Is\_a\_plant\*`)
	unescapedWidth := measureRuneString(lf, fallback, `Is_a_plant*`)
	if escapedWidth != unescapedWidth {
		t.Fatalf("measureRuneString width mismatch: escaped=%d, unescaped=%d", escapedWidth, unescapedWidth)
	}

	cols := []TableImageColumn{
		{Label: "Player", Align: bottools.StringAlignLeft},
		{Label: "Score", Align: bottools.StringAlignRight},
	}
	rows := []TableImageRow{
		{
			Cells: []TableImageCell{
				{Text: `Is\_a\_plant\*`},
				{Text: "100"},
			},
		},
	}
	imgBytes, err := RenderTableImage(cols, rows)
	if err != nil {
		t.Fatalf("RenderTableImage failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(imgBytes)); err != nil {
		t.Fatalf("failed to decode rendered PNG: %v", err)
	}
}

func TestTableImageHangulFallbackFont(t *testing.T) {
	cjk := bottools.GetCJKFallbackSFNT()
	if cjk == nil {
		t.Skip("no CJK/Hangul fallback font available on this system")
	}

	cols := []TableImageColumn{
		{Label: "Player", Align: bottools.StringAlignLeft},
		{Label: "Score", Align: bottools.StringAlignRight},
	}
	rows := []TableImageRow{
		{
			Cells: []TableImageCell{
				{Text: "무모한 해석9"},
				{Text: "100"},
			},
		},
	}
	imgBytes, err := RenderTableImage(cols, rows)
	if err != nil {
		t.Fatalf("RenderTableImage failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(imgBytes)); err != nil {
		t.Fatalf("failed to decode rendered PNG: %v", err)
	}
}

func TestTableImageArtifactIconsPNGAndGIF(t *testing.T) {
	if bottools.LoadLocalEmojiIcon("defl_T4C") == nil {
		t.Skip("local emoji assets not available")
	}
	if bottools.LoadLocalEmojiIcon("metr_T4L") == nil {
		t.Fatalf("expected GIF artifact icon metr_T4L to load")
	}

	cols := []TableImageColumn{
		{Label: "NAME", Align: bottools.StringAlignLeft},
		{Label: "T", IconName: "afx_tachyon_stone_4", Align: bottools.StringAlignCenter},
		{Label: "Q", IconName: "afx_quantum_stone_4", Align: bottools.StringAlignCenter},
		{Label: "DFL", Align: bottools.StringAlignCenter},
		{Label: "MET", Align: bottools.StringAlignCenter},
	}
	rows := []TableImageRow{
		{
			Cells: []TableImageCell{
				{Text: "TestPlayer"},
				{Text: "5√", Color: "green"},
				{Text: "7"},
				{Text: "T4C", IconName: "defl_T4C"},
				{Text: "T4L", IconName: "metr_T4L"},
			},
		},
	}
	imgBytes, err := RenderTableImage(cols, rows)
	if err != nil {
		t.Fatalf("RenderTableImage failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(imgBytes)); err != nil {
		t.Fatalf("failed to decode rendered PNG: %v", err)
	}
}
