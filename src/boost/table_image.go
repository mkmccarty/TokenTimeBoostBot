package boost

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type TableImageColumn struct {
	Label    string
	IconName string // optional local PNG name in emoji/ (without .png), falls back to Label
	Align    bottools.StringAlign
}

type TableImageCell struct {
	Text             string
	IconName         string // optional local PNG/GIF name in emoji/ (without extension), falls back to Text
	TrailingIconName string // optional local PNG/GIF name in emoji/ rendered immediately after Text
	Color            string // "green", "red", "blue", or "" (default)
}

type TableImageRow struct {
	Cells        []TableImageCell
	DividerAfter bool
}

type loadedFont struct {
	face     font.Face
	sfntFont *sfnt.Font
}

func loadContractReportFont(fontSize float64) loadedFont {
	candidates := []string{
		filepath.Join(config.BannerPath, "Always Together.otf"),
		"./banners/Always Together.otf",
		"./emoji/Always Together.otf",
		"../banners/Always Together.otf",
		"../../banners/Always Together.otf",
		"../emoji/Always Together.otf",
		"../../emoji/Always Together.otf",
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		sfFont, err := sfnt.Parse(data)
		if err != nil {
			continue
		}
		face, err := opentype.NewFace(sfFont, &opentype.FaceOptions{
			Size:    fontSize,
			DPI:     72,
			Hinting: font.HintingFull,
		})
		if err == nil {
			return loadedFont{face: face, sfntFont: sfFont}
		}
	}
	return loadedFont{face: basicfont.Face7x13, sfntFont: nil}
}

func loadEmojiFallbackFont(fontSize float64) font.Face {
	sfFont := bottools.GetGoRegularSFNT()
	if sfFont != nil {
		face, err := opentype.NewFace(sfFont, &opentype.FaceOptions{
			Size:    fontSize,
			DPI:     72,
			Hinting: font.HintingFull,
		})
		if err == nil {
			return face
		}
	}
	return basicfont.Face7x13
}

func isGameFontRune(lf loadedFont, sfBuf *sfnt.Buffer, r rune) bool {
	if lf.sfntFont == nil {
		return false
	}
	if r < 32 || r > 126 {
		return false
	}
	idx, err := lf.sfntFont.GlyphIndex(sfBuf, r)
	return err == nil && idx != 0
}

func emojiMetrics(lf loadedFont) (size, advance int) {
	return bottools.EmojiMetrics(lf.face)
}

func measureRuneString(lf loadedFont, fallbackFace font.Face, str string) int {
	str = ei.NormalizePlayerNameForDisplay(bottools.UnescapeDiscordMarkdown(str))
	if lf.sfntFont == nil {
		return font.MeasureString(lf.face, str).Ceil()
	}
	var sfBuf sfnt.Buffer
	allGameFont := true
	for _, r := range str {
		if !isGameFontRune(lf, &sfBuf, r) {
			allGameFont = false
			break
		}
	}
	if allGameFont {
		return font.MeasureString(lf.face, str).Ceil()
	}

	_, emojiAdv := emojiMetrics(lf)
	var cjkFace font.Face
	totalW := 0
	it := graphemes.FromString(str)
	for it.Next() {
		cluster := it.Value()
		if bottools.LoadEmojiImage(cluster) != nil {
			totalW += emojiAdv
			continue
		}
		for _, r := range cluster {
			if isGameFontRune(lf, &sfBuf, r) {
				totalW += font.MeasureString(lf.face, string(r)).Ceil()
			} else {
				f := bottools.ChooseFallbackFace(r, fallbackFace, &cjkFace, &sfBuf)
				totalW += font.MeasureString(f, string(r)).Ceil()
			}
		}
	}
	return totalW
}

func drawRuneStringAt(img *image.RGBA, lf loadedFont, fallbackFace font.Face, str string, startX, drawY int, c color.Color) {
	drawRuneStringInternal(img, lf, fallbackFace, str, startX, drawY, c, true)
}

func drawRuneStringInternal(img *image.RGBA, lf loadedFont, fallbackFace font.Face, str string, startX, drawY int, c color.Color, drawEmojis bool) {
	str = ei.NormalizePlayerNameForDisplay(bottools.UnescapeDiscordMarkdown(str))
	if lf.sfntFont == nil {
		d := &font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(c),
			Face: lf.face,
			Dot:  fixed.Point26_6{X: fixed.I(startX), Y: fixed.I(drawY)},
		}
		d.DrawString(str)
		return
	}

	var sfBuf sfnt.Buffer
	allGameFont := true
	for _, r := range str {
		if !isGameFontRune(lf, &sfBuf, r) {
			allGameFont = false
			break
		}
	}
	if allGameFont {
		d := &font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(c),
			Face: lf.face,
			Dot:  fixed.Point26_6{X: fixed.I(startX), Y: fixed.I(drawY)},
		}
		d.DrawString(str)
		return
	}

	metrics := lf.face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()
	emojiSize, emojiAdv := emojiMetrics(lf)
	emojiTopY := drawY - ascent + (ascent+descent-emojiSize)/2

	var cjkFace font.Face
	currentX := startX
	it := graphemes.FromString(str)
	for it.Next() {
		cluster := it.Value()
		if emojiImg := bottools.LoadEmojiImage(cluster); emojiImg != nil {
			if drawEmojis {
				dstRect := image.Rect(currentX, emojiTopY, currentX+emojiSize, emojiTopY+emojiSize)
				xdraw.CatmullRom.Scale(img, dstRect, emojiImg, emojiImg.Bounds(), xdraw.Over, nil)
			}
			currentX += emojiAdv
			continue
		}
		for _, r := range cluster {
			rStr := string(r)
			var f font.Face
			if isGameFontRune(lf, &sfBuf, r) {
				f = lf.face
			} else {
				f = bottools.ChooseFallbackFace(r, fallbackFace, &cjkFace, &sfBuf)
			}
			d := &font.Drawer{
				Dst:  img,
				Src:  image.NewUniform(c),
				Face: f,
				Dot:  fixed.Point26_6{X: fixed.I(currentX), Y: fixed.I(drawY)},
			}
			d.DrawString(rStr)
			currentX += font.MeasureString(f, rStr).Ceil()
		}
	}
}

// drawRuneStringBoldAt draws text with a bold appearance by overdrawing with subtle horizontal offset.
func drawRuneStringBoldAt(img *image.RGBA, lf loadedFont, fallbackFace font.Face, str string, startX, drawY int, c color.Color) {
	drawRuneStringInternal(img, lf, fallbackFace, str, startX, drawY, c, true)
	drawRuneStringInternal(img, lf, fallbackFace, str, startX+1, drawY, c, false)
}

func isRarityBadgeIcon(name string) bool {
	return name == "legendary" || name == "epic" || name == "rare"
}

func drawRarityBadge(img *image.RGBA, name string, dstRect image.Rectangle) {
	var fill color.RGBA
	switch name {
	case "legendary":
		fill = color.RGBA{R: 0xf5, G: 0xb8, B: 0x00, A: 255}
	case "epic":
		fill = color.RGBA{R: 0xa8, G: 0x55, B: 0xf7, A: 255}
	case "rare":
		fill = color.RGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 255}
	default:
		return
	}
	cx := float64(dstRect.Min.X+dstRect.Max.X) / 2.0
	cy := float64(dstRect.Min.Y+dstRect.Max.Y) / 2.0
	rad := float64(min(dstRect.Dx(), dstRect.Dy()))/2.0 - 1.0
	for y := dstRect.Min.Y; y < dstRect.Max.Y; y++ {
		for x := dstRect.Min.X; x < dstRect.Max.X; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			if dx*dx+dy*dy <= rad*rad {
				img.Set(x, y, fill)
			}
		}
	}
}

// RenderTableImage renders a generic table of columns and rows as a PNG image.
func RenderTableImage(cols []TableImageColumn, rows []TableImageRow) ([]byte, error) {
	const scale = 2
	lf := loadContractReportFont(24.0 * scale)
	fallbackFace := loadEmojiFallbackFont(21.0 * scale)

	metrics := lf.face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()
	cellPadX := 9 * scale
	padX := 15 * scale
	padY := 15 * scale

	emojiSize, _ := emojiMetrics(lf)
	cellIconSize := max(emojiSize, ascent+descent-2*scale)

	// Compute max pixel width per column
	colWidths := make([]int, len(cols))
	colHeaderIcons := make([]image.Image, len(cols))
	for i, col := range cols {
		var maxW int
		if col.IconName != "" {
			if icon := bottools.LoadLocalEmojiIcon(col.IconName); icon != nil {
				colHeaderIcons[i] = icon
				maxW = cellIconSize
			}
		}
		if colHeaderIcons[i] == nil {
			maxW = measureRuneString(lf, fallbackFace, col.Label)
		}
		for _, row := range rows {
			if i < len(row.Cells) {
				cell := row.Cells[i]
				var w int
				if cell.IconName != "" && (bottools.LoadLocalEmojiIcon(cell.IconName) != nil || isRarityBadgeIcon(cell.IconName)) {
					w = cellIconSize
				} else {
					w = measureRuneString(lf, fallbackFace, cell.Text)
					if cell.TrailingIconName != "" && bottools.LoadLocalEmojiIcon(cell.TrailingIconName) != nil {
						w += 3*scale + cellIconSize
					}
				}
				if w > maxW {
					maxW = w
				}
			}
		}
		colWidths[i] = maxW + cellPadX*2
	}

	// Calculate column start X positions
	colX := make([]int, len(cols)+1)
	colX[0] = padX
	for i := 0; i < len(cols); i++ {
		colX[i+1] = colX[i] + colWidths[i]
	}

	bgColor := color.RGBA{R: 0x1e, G: 0x1f, B: 0x22, A: 255}          // Discord dark theme
	headerColor := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 255}      // Pure White
	dividerColor := color.RGBA{R: 0x4e, G: 0x50, B: 0x58, A: 255}     // Dark gray
	defaultTextColor := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 255} // Pure Bright White

	getColor := func(colorName string) color.RGBA {
		switch colorName {
		case "green":
			return color.RGBA{R: 0x57, G: 0xf2, B: 0x87, A: 255}
		case "red":
			return color.RGBA{R: 0xed, G: 0x42, B: 0x45, A: 255}
		case "blue":
			return color.RGBA{R: 0x58, G: 0x65, B: 0xf2, A: 255}
		default:
			return defaultTextColor
		}
	}

	rowH := max(24*scale, ascent+descent+4*scale)
	headerGap := 6 * scale
	dividerToRowGap := 6 * scale
	headerH := ascent + descent + headerGap

	dividerExtraH := 0
	dividerGap := 6 * scale
	for _, row := range rows {
		if row.DividerAfter {
			dividerExtraH += dividerGap*2 + scale
		}
	}

	imgW := colX[len(cols)] + padX
	imgH := padY*2 + headerH + dividerToRowGap + len(rows)*rowH + dividerExtraH

	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{bgColor}, image.Point{}, draw.Src)

	drawCellTextAt := func(str string, colIdx, drawY int, c color.Color) {
		textW := measureRuneString(lf, fallbackFace, str)
		xStart := colX[colIdx]
		xEnd := colX[colIdx+1]
		w := colWidths[colIdx]

		var drawX int
		switch cols[colIdx].Align {
		case bottools.StringAlignLeft:
			drawX = xStart + cellPadX
		case bottools.StringAlignRight, bottools.StringAlignCenterRight:
			drawX = xEnd - cellPadX - textW
		case bottools.StringAlignCenter:
			drawX = xStart + (w-textW)/2
		}

		drawRuneStringAt(img, lf, fallbackFace, str, drawX, drawY, c)
	}

	drawCellIconAt := func(icon image.Image, colIdx, baselineY int) {
		xStart := colX[colIdx]
		xEnd := colX[colIdx+1]
		w := colWidths[colIdx]
		var drawX int
		switch cols[colIdx].Align {
		case bottools.StringAlignLeft:
			drawX = xStart + cellPadX
		case bottools.StringAlignRight, bottools.StringAlignCenterRight:
			drawX = xEnd - cellPadX - cellIconSize
		case bottools.StringAlignCenter:
			drawX = xStart + (w-cellIconSize)/2
		}
		topY := baselineY - ascent + (ascent+descent-cellIconSize)/2
		dstRect := image.Rect(drawX, topY, drawX+cellIconSize, topY+cellIconSize)
		xdraw.CatmullRom.Scale(img, dstRect, icon, icon.Bounds(), xdraw.Over, nil)
	}

	// Draw Header
	headerY := padY + ascent
	for i, col := range cols {
		if icon := colHeaderIcons[i]; icon != nil {
			drawCellIconAt(icon, i, headerY)
			continue
		}
		drawCellTextAt(col.Label, i, headerY, headerColor)
	}

	// Draw Horizontal Divider Line
	divY := padY + headerH
	for y := divY; y < divY+scale; y++ {
		for x := padX; x < imgW-padX; x++ {
			img.Set(x, y, dividerColor)
		}
	}

	drawCellIconOrBadgeAt := func(name string, colIdx, baselineY int) bool {
		icon := bottools.LoadLocalEmojiIcon(name)
		if icon == nil && !isRarityBadgeIcon(name) {
			return false
		}
		xStart := colX[colIdx]
		xEnd := colX[colIdx+1]
		w := colWidths[colIdx]
		var drawX int
		switch cols[colIdx].Align {
		case bottools.StringAlignLeft:
			drawX = xStart + cellPadX
		case bottools.StringAlignRight, bottools.StringAlignCenterRight:
			drawX = xEnd - cellPadX - cellIconSize
		case bottools.StringAlignCenter:
			drawX = xStart + (w-cellIconSize)/2
		}
		topY := baselineY - ascent + (ascent+descent-cellIconSize)/2
		dstRect := image.Rect(drawX, topY, drawX+cellIconSize, topY+cellIconSize)
		if icon != nil {
			xdraw.CatmullRom.Scale(img, dstRect, icon, icon.Bounds(), xdraw.Over, nil)
		} else {
			drawRarityBadge(img, name, dstRect)
		}
		return true
	}

	drawCellTextAndIconAt := func(cell TableImageCell, colIdx, drawY int, c color.Color) {
		textW := measureRuneString(lf, fallbackFace, cell.Text)
		var trailIcon image.Image
		if cell.TrailingIconName != "" {
			trailIcon = bottools.LoadLocalEmojiIcon(cell.TrailingIconName)
		}
		totalW := textW
		iconGap := 3 * scale
		if trailIcon != nil {
			totalW += iconGap + cellIconSize
		}

		xStart := colX[colIdx]
		xEnd := colX[colIdx+1]
		w := colWidths[colIdx]

		var drawX int
		switch cols[colIdx].Align {
		case bottools.StringAlignLeft:
			drawX = xStart + cellPadX
		case bottools.StringAlignRight, bottools.StringAlignCenterRight:
			drawX = xEnd - cellPadX - totalW
		case bottools.StringAlignCenter:
			drawX = xStart + (w-totalW)/2
		}

		drawRuneStringAt(img, lf, fallbackFace, cell.Text, drawX, drawY, c)
		if trailIcon != nil {
			iconX := drawX + textW + iconGap
			topY := drawY - ascent + (ascent+descent-cellIconSize)/2
			dstRect := image.Rect(iconX, topY, iconX+cellIconSize, topY+cellIconSize)
			xdraw.CatmullRom.Scale(img, dstRect, trailIcon, trailIcon.Bounds(), xdraw.Over, nil)
		}
	}

	// Draw Data Rows
	currentY := divY + dividerToRowGap + ascent
	for _, row := range rows {
		for cIdx, cell := range row.Cells {
			if cIdx < len(cols) {
				if cell.IconName != "" && drawCellIconOrBadgeAt(cell.IconName, cIdx, currentY) {
					continue
				}
				drawCellTextAndIconAt(cell, cIdx, currentY, getColor(cell.Color))
			}
		}
		if row.DividerAfter {
			lineY := currentY + descent + dividerGap
			for y := lineY; y < lineY+scale; y++ {
				for x := padX; x < imgW-padX; x++ {
					img.Set(x, y, dividerColor)
				}
			}
			currentY += rowH + dividerGap*2 + scale
		} else {
			currentY += rowH
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
