package boost

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type playstylePalette struct {
	Name   string
	Accent color.RGBA
	Badge  color.RGBA
	Stops  [5]color.RGBA
}

var (
	graphBgColor         = color.RGBA{R: 0x16, G: 0x17, B: 0x1A, A: 255}
	graphCardBg          = color.RGBA{R: 0x21, G: 0x23, B: 0x28, A: 255}
	graphCardBorder      = color.RGBA{R: 0x32, G: 0x35, B: 0x3D, A: 255}
	graphSubCardBg       = color.RGBA{R: 0x19, G: 0x1B, B: 0x1F, A: 255}
	graphCellZeroBg      = color.RGBA{R: 0x18, G: 0x19, B: 0x1D, A: 255}
	graphCellZeroBorder  = color.RGBA{R: 0x26, G: 0x28, B: 0x2F, A: 255}
	graphTextBright      = color.RGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 255}
	graphTextSecondary   = color.RGBA{R: 0xCB, G: 0xD5, B: 0xE1, A: 255}
	graphTextMuted       = color.RGBA{R: 0x8B, G: 0x95, B: 0xA5, A: 255}
	graphTextDarkInk     = color.RGBA{R: 0x10, G: 0x12, B: 0x16, A: 255}
	graphDropGold        = color.RGBA{R: 0xF5, G: 0xC4, B: 0x31, A: 255}
	graphDropColTint     = color.RGBA{R: 0x35, G: 0x2E, B: 0x18, A: 255}
	graphGridLineColor   = color.RGBA{R: 0x2B, G: 0x2E, B: 0x36, A: 255}
	graphOtherStyleColor = color.RGBA{R: 0x94, G: 0xA3, B: 0xB8, A: 255}
)

func paletteForPlaystyle(ps int, isCombined bool) playstylePalette {
	if isCombined {
		return playstylePalette{
			Name:   "All Playstyles",
			Accent: color.RGBA{R: 0xF5, G: 0xC4, B: 0x31, A: 255},
			Badge:  color.RGBA{R: 0x3B, G: 0x31, B: 0x16, A: 255},
			Stops: [5]color.RGBA{
				{R: 0x22, G: 0x26, B: 0x42, A: 255},
				{R: 0x3B, G: 0x4C, B: 0x9B, A: 255},
				{R: 0x8B, G: 0x46, B: 0xB8, A: 255},
				{R: 0xE8, G: 0x7A, B: 0x2E, A: 255},
				{R: 0xFD, G: 0xE0, B: 0x47, A: 255},
			},
		}
	}
	switch ps {
	case ContractPlaystyleChill:
		return playstylePalette{
			Name:   "Chill",
			Accent: color.RGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255},
			Badge:  color.RGBA{R: 0x15, G: 0x32, B: 0x46, A: 255},
			Stops: [5]color.RGBA{
				{R: 0x17, G: 0x2A, B: 0x3D, A: 255},
				{R: 0x1D, G: 0x4E, B: 0x89, A: 255},
				{R: 0x02, G: 0x84, B: 0xC7, A: 255},
				{R: 0x38, G: 0xBD, B: 0xF8, A: 255},
				{R: 0xBA, G: 0xE6, B: 0xFD, A: 255},
			},
		}
	case ContractPlaystyleACOCooperative:
		return playstylePalette{
			Name:   "ACO Cooperative",
			Accent: color.RGBA{R: 0x34, G: 0xD3, B: 0x99, A: 255},
			Badge:  color.RGBA{R: 0x14, G: 0x38, B: 0x2B, A: 255},
			Stops: [5]color.RGBA{
				{R: 0x14, G: 0x2E, B: 0x25, A: 255},
				{R: 0x0F, G: 0x5C, B: 0x43, A: 255},
				{R: 0x05, G: 0x96, B: 0x69, A: 255},
				{R: 0x34, G: 0xD3, B: 0x99, A: 255},
				{R: 0xA7, G: 0xF3, B: 0xD0, A: 255},
			},
		}
	case ContractPlaystyleFastrun:
		return playstylePalette{
			Name:   "Fastrun",
			Accent: color.RGBA{R: 0xFB, G: 0x92, B: 0x3C, A: 255},
			Badge:  color.RGBA{R: 0x3F, G: 0x26, B: 0x13, A: 255},
			Stops: [5]color.RGBA{
				{R: 0x33, G: 0x1F, B: 0x14, A: 255},
				{R: 0x7C, G: 0x2D, B: 0x12, A: 255},
				{R: 0xC2, G: 0x41, B: 0x0C, A: 255},
				{R: 0xFB, G: 0x92, B: 0x3C, A: 255},
				{R: 0xFE, G: 0xE2, B: 0x8A, A: 255},
			},
		}
	case ContractPlaystyleLeaderboard:
		return playstylePalette{
			Name:   "Leaderboard",
			Accent: color.RGBA{R: 0xF8, G: 0x71, B: 0x71, A: 255},
			Badge:  color.RGBA{R: 0x42, G: 0x1B, B: 0x1F, A: 255},
			Stops: [5]color.RGBA{
				{R: 0x33, G: 0x17, B: 0x1B, A: 255},
				{R: 0x7F, G: 0x1D, B: 0x1D, A: 255},
				{R: 0xDC, G: 0x26, B: 0x26, A: 255},
				{R: 0xF8, G: 0x71, B: 0x71, A: 255},
				{R: 0xFE, G: 0xCA, B: 0xCA, A: 255},
			},
		}
	default:
		return playstylePalette{
			Name:   playstyleDisplayName(ps),
			Accent: graphOtherStyleColor,
			Badge:  color.RGBA{R: 0x27, G: 0x2B, B: 0x34, A: 255},
			Stops: [5]color.RGBA{
				{R: 0x22, G: 0x26, B: 0x30, A: 255},
				{R: 0x3B, G: 0x44, B: 0x54, A: 255},
				{R: 0x64, G: 0x74, B: 0x8B, A: 255},
				{R: 0x94, G: 0xA3, B: 0xB8, A: 255},
				{R: 0xE2, G: 0xE8, B: 0xF0, A: 255},
			},
		}
	}
}

func samplePaletteRamp(stops [5]color.RGBA, norm float64) color.RGBA {
	if norm <= 0 {
		return stops[0]
	}
	if norm >= 1 {
		return stops[4]
	}
	// Slight gamma lift so moderate activity stands out against drop-hour spikes.
	curved := math.Pow(norm, 0.72)
	scaled := curved * 4.0
	idx := int(math.Floor(scaled))
	if idx >= 4 {
		return stops[4]
	}
	frac := scaled - float64(idx)
	a := stops[idx]
	b := stops[idx+1]
	return color.RGBA{
		R: uint8(math.Round(float64(a.R) + (float64(b.R)-float64(a.R))*frac)),
		G: uint8(math.Round(float64(a.G) + (float64(b.G)-float64(a.G))*frac)),
		B: uint8(math.Round(float64(a.B) + (float64(b.B)-float64(a.B))*frac)),
		A: 255,
	}
}

func contrastInkForBg(bg color.RGBA) color.RGBA {
	lum := (0.299*float64(bg.R) + 0.587*float64(bg.G) + 0.114*float64(bg.B)) / 255.0
	if lum > 0.57 {
		return graphTextDarkInk
	}
	return graphTextBright
}

var (
	goRegularSFNTOnce sync.Once
	goRegularSFNT     *sfnt.Font
)

func sanitizeGoFontLabel(raw string, fallback string, maxRunes int) string {
	goRegularSFNTOnce.Do(func() {
		if parsed, err := sfnt.Parse(goregular.TTF); err == nil {
			goRegularSFNT = parsed
		}
	})
	var buf sfnt.Buffer
	var runes []rune
	prevSpace := true
	for _, r := range strings.TrimSpace(raw) {
		if r == ' ' || r == '\t' {
			if !prevSpace {
				runes = append(runes, ' ')
				prevSpace = true
			}
			continue
		}
		if r < 32 {
			continue
		}
		if goRegularSFNT != nil {
			idx, err := goRegularSFNT.GlyphIndex(&buf, r)
			if err != nil || idx == 0 {
				continue
			}
		} else if r > 126 {
			continue
		}
		runes = append(runes, r)
		prevSpace = false
	}
	cleaned := strings.TrimSpace(string(runes))
	if cleaned == "" {
		return fallback
	}
	rSlice := []rune(cleaned)
	if maxRunes > 3 && len(rSlice) > maxRunes {
		cleaned = strings.TrimSpace(string(rSlice[:maxRunes-1])) + "…"
	}
	return cleaned
}

func loadGoTTF(ttfBytes []byte, size float64) font.Face {
	sf, err := opentype.Parse(ttfBytes)
	if err == nil {
		face, err := opentype.NewFace(sf, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingFull,
		})
		if err == nil {
			return face
		}
	}
	return basicfont.Face7x13
}

type graphFonts struct {
	title    loadedFont
	titleFB  font.Face
	subTitle font.Face
	bold15   font.Face
	bold13   font.Face
	bold11   font.Face
	reg13    font.Face
	reg11    font.Face
	reg10    font.Face
}

func loadGraphFonts() graphFonts {
	return graphFonts{
		title:    loadContractReportFont(26),
		titleFB:  loadGoTTF(gobold.TTF, 23),
		subTitle: loadGoTTF(goregular.TTF, 13),
		bold15:   loadGoTTF(gobold.TTF, 15),
		bold13:   loadGoTTF(gobold.TTF, 13),
		bold11:   loadGoTTF(gobold.TTF, 11),
		reg13:    loadGoTTF(goregular.TTF, 13),
		reg11:    loadGoTTF(goregular.TTF, 11),
		reg10:    loadGoTTF(goregular.TTF, 10),
	}
}

func drawFaceText(img *image.RGBA, face font.Face, text string, x, y int, col color.Color) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(x), Y: fixed.I(y)},
	}
	d.DrawString(text)
}

func measureFaceText(face font.Face, text string) int {
	return font.MeasureString(face, text).Ceil()
}

func drawFaceCentered(img *image.RGBA, face font.Face, text string, centerX, baselineY int, col color.Color) {
	w := measureFaceText(face, text)
	drawFaceText(img, face, text, centerX-w/2, baselineY, col)
}

func drawFaceRight(img *image.RGBA, face font.Face, text string, rightX, baselineY int, col color.Color) {
	w := measureFaceText(face, text)
	drawFaceText(img, face, text, rightX-w, baselineY, col)
}

func formatCellMetric(v float64) string {
	if v <= 0 {
		return ""
	}
	if v >= 9.95 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	if v < 0.1 {
		return ".1"
	}
	rounded := math.Round(v*10) / 10
	if math.Abs(rounded-math.Round(rounded)) < 0.05 && rounded >= 0.95 {
		return fmt.Sprintf("%.0f", math.Round(rounded))
	}
	if rounded < 1.0 {
		return fmt.Sprintf(".%d", int(math.Round(rounded*10)))
	}
	return fmt.Sprintf("%.1f", rounded)
}

func formatCompactHours(v float64) string {
	if v <= 0 {
		return "0h"
	}
	if v >= 100 {
		return fmt.Sprintf("%.0fh", math.Round(v))
	}
	return fmt.Sprintf("%.1fh", v)
}

func formatAvgBoostMetric(stats *PlaystyleActivityStats) string {
	if stats == nil || stats.TotalRuns == 0 {
		return "—"
	}
	if stats.KnownEndRuns == 0 {
		return "1h00m (est)"
	}
	avg := stats.KnownDurationSum / time.Duration(stats.KnownEndRuns)
	mins := int(math.Round(avg.Minutes()))
	if mins < 1 {
		mins = 1
	}
	if mins >= 60 {
		return fmt.Sprintf("%dh%02dm", mins/60, mins%60)
	}
	return fmt.Sprintf("%dm", mins)
}

// RenderContractActivityGraph renders a full-detail 7x24 day-by-hour activity heatmap
// plus a 24-hour profile chart for either all playstyles combined or one specific playstyle.
func RenderContractActivityGraph(ds *ContractActivityDataset, playStyle int, isCombined bool) ([]byte, error) {
	var stats *PlaystyleActivityStats
	if isCombined {
		stats = &ds.Combined
	} else {
		stats = ds.StatsForPlaystyle(playStyle)
	}
	pal := paletteForPlaystyle(playStyle, isCombined)
	f := loadGraphFonts()

	const (
		imgW     = 1160
		imgH     = 768
		outerPad = 22
		cardW    = imgW - outerPad*2 // 1116
	)

	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{graphBgColor}, image.Point{}, draw.Src)

	// 1. Header Card
	headerRect := image.Rect(outerPad, outerPad, outerPad+cardW, outerPad+92)
	drawRoundedBox(img, headerRect, 12, graphCardBg, graphCardBorder)
	// Left accent stripe inside header
	stripeRect := image.Rect(headerRect.Min.X+14, headerRect.Min.Y+16, headerRect.Min.X+20, headerRect.Max.Y-16)
	drawRoundedBox(img, stripeRect, 3, pal.Accent, nil)

	headingPrefix := "Contract Activity"
	scopeFallback := "All Servers"
	if ds.ServerScoped {
		headingPrefix = "Server Activity"
		scopeFallback = "This Server"
	}
	scopeLabel := sanitizeGoFontLabel(ds.ScopeLabel, scopeFallback, 28)

	windowPrefix := "All-time"
	titleWindowSuffix := ""
	if strings.TrimSpace(ds.WindowLabel) != "" {
		windowPrefix = strings.TrimSpace(ds.WindowLabel)
		titleWindowSuffix = " (" + windowPrefix + ")"
	}

	titleText := fmt.Sprintf("%s — %s%s", headingPrefix, pal.Name, titleWindowSuffix)
	drawRuneStringBoldAt(img, f.title, f.titleFB, titleText, headerRect.Min.X+32, headerRect.Min.Y+42, graphTextBright)

	tzLabel := ds.Timezone
	if tzLabel == "" {
		tzLabel = "PT"
	}
	subDetail := fmt.Sprintf("%s active hours (%s, 1h assumed if end unknown)", windowPrefix, tzLabel)
	if ds.WindowLabel == "" && stats.TotalRuns > 0 && !stats.EarliestRun.IsZero() && !stats.LatestRun.IsZero() {
		startMonth := stats.EarliestRun.Format("Jan 2006")
		endMonth := stats.LatestRun.Format("Jan 2006")
		span := startMonth
		if startMonth != endMonth {
			span = startMonth + " – " + endMonth
		}
		subDetail = fmt.Sprintf("%s · Active hours (%s, 1h assumed if end unknown)", span, tzLabel)
	}
	scopeX := headerRect.Min.X + 32
	scopeCol := graphTextSecondary
	if ds.ServerScoped {
		scopeCol = pal.Accent
	}
	drawFaceText(img, f.bold13, scopeLabel, scopeX, headerRect.Min.Y+70, scopeCol)
	scopeW := measureFaceText(f.bold13, scopeLabel)
	drawFaceText(img, f.subTitle, " · "+subDetail, scopeX+scopeW, headerRect.Min.Y+70, graphTextMuted)

	// KPI Chips on right side of Header Card
	peakDay, peakHour, _ := stats.PeakSlot()
	peakStr := "—"
	if stats.TotalRuns > 0 {
		peakStr = fmt.Sprintf("%s %s", graphDayNames[peakDay], formatHourAmPm(peakHour))
	}
	kpis := []struct {
		label string
		value string
		col   color.RGBA
	}{
		{"TOTAL RUNS", fmt.Sprintf("%d", stats.TotalRuns), graphTextBright},
		{"ACTIVE HOURS", formatCompactHours(stats.TotalActiveHours), pal.Accent},
		{"AVG BOOST", formatAvgBoostMetric(stats), graphTextSecondary},
		{"PEAK WINDOW", peakStr, graphDropGold},
	}

	const (
		kpiW   = 118
		kpiH   = 62
		kpiGap = 8
	)
	kpiStartX := headerRect.Max.X - 16 - (len(kpis)*kpiW + (len(kpis)-1)*kpiGap)
	kpiY := headerRect.Min.Y + 15
	for i, k := range kpis {
		kx := kpiStartX + i*(kpiW+kpiGap)
		kr := image.Rect(kx, kpiY, kx+kpiW, kpiY+kpiH)
		drawRoundedBox(img, kr, 8, graphSubCardBg, graphCardBorder)
		drawFaceCentered(img, f.reg10, k.label, kx+kpiW/2, kpiY+21, graphTextMuted)
		drawFaceCentered(img, f.bold15, k.value, kx+kpiW/2, kpiY+46, k.col)
	}

	// 2. Heatmap Card (7 Days x 24 Hours + Day Totals)
	heatCard := image.Rect(outerPad, headerRect.Max.Y+14, outerPad+cardW, headerRect.Max.Y+14+372)
	drawRoundedBox(img, heatCard, 12, graphCardBg, graphCardBorder)

	heatTitle := "Weekly Activity by Day & Hour"
	drawFaceText(img, f.bold15, heatTitle, heatCard.Min.X+18, heatCard.Min.Y+28, graphTextBright)
	heatTitleW := measureFaceText(f.bold15, heatTitle)
	drawFaceText(img, f.reg11, fmt.Sprintf("Cell value = active contract-hours · 9a %s = standard contract drop", tzLabel), heatCard.Min.X+18+heatTitleW+14, heatCard.Min.Y+28, graphTextMuted)

	// Find max cell value & day totals
	maxCell := 0.0
	for d := range 7 {
		for h := range 24 {
			if stats.ActiveHours[d][h] > maxCell {
				maxCell = stats.ActiveHours[d][h]
			}
		}
	}
	dayHours, dayStarts := stats.DayTotals()
	maxDayHours := 0.0
	for d := range 7 {
		if dayHours[d] > maxDayHours {
			maxDayHours = dayHours[d]
		}
	}

	// Color scale legend on top-right of Heatmap Card
	drawRampLegend(img, f, pal, maxCell, heatCard.Max.X-250, heatCard.Min.Y+14)

	// Grid geometry (shared X coordinates with bottom hourly profile!)
	const (
		gridLeftPad = 64
		cellW       = 35
		cellH       = 34
		colGap      = 3
		rowGap      = 4
		dayBarColW  = 112
	)
	gridOriginX := heatCard.Min.X + gridLeftPad
	gridOriginY := heatCard.Min.Y + 74

	// Subtle highlight behind column 09 (9 AM PT contract drop)
	col9X := gridOriginX + 9*(cellW+colGap)
	dropBand := image.Rect(col9X-2, gridOriginY-34, col9X+cellW+2, gridOriginY+7*cellH+6*rowGap+3)
	drawRoundedBox(img, dropBand, 6, graphDropColTint, nil)

	// Hour labels across top (AM/PM markers + 00..23)
	for h := range 24 {
		cx := gridOriginX + h*(cellW+colGap) + cellW/2
		if h == 9 {
			drawFaceCentered(img, f.bold11, "9a", cx, gridOriginY-20, graphDropGold)
			drawFaceCentered(img, f.bold11, "09", cx, gridOriginY-6, graphDropGold)
		} else {
			if h%3 == 0 {
				drawFaceCentered(img, f.reg10, formatHourAmPm(h), cx, gridOriginY-20, graphTextSecondary)
			}
			drawFaceCentered(img, f.reg10, fmt.Sprintf("%02d", h), cx, gridOriginY-6, graphTextMuted)
		}
	}

	dayColX := gridOriginX + 24*cellW + 23*colGap + 14
	drawFaceText(img, f.bold11, "DAY TOTAL", dayColX, gridOriginY-6, graphTextSecondary)

	// 7 Day rows
	for d := range 7 {
		ry := gridOriginY + d*(cellH+rowGap)
		textMidY := ry + cellH/2 + 5

		// Highlight Mon/Wed/Fri drop days slightly brighter
		dayLabelCol := graphTextSecondary
		if d == 0 || d == 2 || d == 4 {
			dayLabelCol = graphTextBright
		}
		drawFaceText(img, f.bold13, graphDayNames[d], heatCard.Min.X+18, textMidY, dayLabelCol)

		for h := range 24 {
			cx := gridOriginX + h*(cellW+colGap)
			cellRect := image.Rect(cx, ry, cx+cellW, ry+cellH)
			val := stats.ActiveHours[d][h]
			if val <= 0 || maxCell <= 0 {
				border := graphCellZeroBorder
				if h == 9 {
					border = color.RGBA{R: 0x52, G: 0x45, B: 0x20, A: 255}
				}
				drawRoundedBox(img, cellRect, 5, graphCellZeroBg, border)
				continue
			}

			norm := val / maxCell
			fill := samplePaletteRamp(pal.Stops, norm)
			drawRoundedBox(img, cellRect, 5, fill, nil)

			label := formatCellMetric(val)
			if label != "" {
				ink := contrastInkForBg(fill)
				drawFaceCentered(img, f.bold11, label, cx+cellW/2, textMidY-1, ink)
			}
		}

		// Right-side Day Total bar + label
		barMaxW := dayBarColW - 6
		trackRect := image.Rect(dayColX, ry+6, dayColX+barMaxW, ry+cellH-6)
		drawRoundedBox(img, trackRect, 4, graphSubCardBg, graphCellZeroBorder)
		if dayHours[d] > 0 && maxDayHours > 0 {
			fillW := int(math.Round((dayHours[d] / maxDayHours) * float64(barMaxW)))
			if fillW < 6 {
				fillW = 6
			}
			if fillW > barMaxW {
				fillW = barMaxW
			}
			barFill := samplePaletteRamp(pal.Stops, 0.34)
			drawRoundedBox(img, image.Rect(dayColX, ry+6, dayColX+fillW, ry+cellH-6), 4, barFill, nil)
		}
		daySummary := fmt.Sprintf("%.1fh (%d)", dayHours[d], dayStarts[d])
		if dayHours[d] >= 100 {
			daySummary = fmt.Sprintf("%.0fh (%d)", dayHours[d], dayStarts[d])
		}
		drawFaceText(img, f.bold11, daySummary, dayColX+6, textMidY-1, graphTextBright)
	}

	// 3. Bottom Hourly Profile Card (aligned column-for-column with the 24 hours above)
	profCard := image.Rect(outerPad, heatCard.Max.Y+14, outerPad+cardW, imgH-outerPad)
	drawRoundedBox(img, profCard, 12, graphCardBg, graphCardBorder)

	if isCombined {
		drawCombinedHourlyProfile(img, f, ds, profCard, gridOriginX, cellW, colGap, dayColX, dayBarColW)
	} else {
		drawSingleStyleHourlyProfile(img, f, stats, pal, profCard, gridOriginX, cellW, colGap, dayColX, dayBarColW)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func drawRampLegend(img *image.RGBA, f graphFonts, pal playstylePalette, maxVal float64, x, y int) {
	drawFaceRight(img, f.reg10, "0", x+28, y+14, graphTextMuted)
	barX := x + 34
	barW := 130
	barH := 12
	for i := range barW {
		t := float64(i) / float64(barW-1)
		c := samplePaletteRamp(pal.Stops, t)
		for py := y + 4; py < y+4+barH; py++ {
			img.Set(barX+i, py, c)
		}
	}
	drawRoundedBox(img, image.Rect(barX, y+4, barX+barW, y+4+barH), 0, nil, graphCardBorder)
	maxStr := "0h"
	if maxVal > 0 {
		maxStr = fmt.Sprintf("%.1fh max", maxVal)
		if maxVal >= 20 {
			maxStr = fmt.Sprintf("%.0fh max", maxVal)
		}
	}
	drawFaceText(img, f.reg10, maxStr, barX+barW+6, y+14, graphTextSecondary)
}

func drawCombinedHourlyProfile(
	img *image.RGBA,
	f graphFonts,
	ds *ContractActivityDataset,
	card image.Rectangle,
	gridOriginX, cellW, colGap, rightColX, rightColW int,
) {
	profTitle := "24-Hour Activity Profile by Playstyle"
	drawFaceText(img, f.bold15, profTitle, card.Min.X+18, card.Min.Y+28, graphTextBright)
	profTitleW := measureFaceText(f.bold15, profTitle)
	drawFaceText(img, f.reg11, "Stacked active contract-hours · Number above bar = contract starts", card.Min.X+18+profTitleW+14, card.Min.Y+28, graphTextMuted)

	var styleHourly [4][24]float64
	for idx, ps := range trackedPlaystyles {
		st := ds.StatsForPlaystyle(ps)
		styleHourly[idx], _ = st.HourTotals()
	}
	combHours, combStarts := ds.Combined.HourTotals()
	maxHour := 0.0
	for h := range 24 {
		if combHours[h] > maxHour {
			maxHour = combHours[h]
		}
	}

	chartTop := card.Min.Y + 56
	chartBottom := card.Max.Y - 34
	chartH := chartBottom - chartTop

	// Subtle horizontal reference lines (50%, 100%)
	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := chartBottom - int(math.Round(frac*float64(chartH)))
		for x := gridOriginX; x < gridOriginX+24*cellW+23*colGap; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxHour > 0 && frac > 0 {
			lbl := fmt.Sprintf("%.0fh", maxHour*frac)
			if maxHour*frac < 10 {
				lbl = fmt.Sprintf("%.1fh", maxHour*frac)
			}
			drawFaceRight(img, f.reg10, lbl, gridOriginX-8, ly+4, graphTextMuted)
		}
	}

	styleColors := [4]color.RGBA{
		paletteForPlaystyle(ContractPlaystyleChill, false).Accent,
		paletteForPlaystyle(ContractPlaystyleACOCooperative, false).Accent,
		paletteForPlaystyle(ContractPlaystyleFastrun, false).Accent,
		paletteForPlaystyle(ContractPlaystyleLeaderboard, false).Accent,
	}

	for h := range 24 {
		bx := gridOriginX + h*(cellW+colGap) + 3
		bw := cellW - 6
		if combHours[h] > 0 && maxHour > 0 {
			curBottom := chartBottom
			for sIdx := range 4 {
				val := styleHourly[sIdx][h]
				if val <= 0 {
					continue
				}
				segH := int(math.Round((val / maxHour) * float64(chartH)))
				if segH < 2 {
					segH = 2
				}
				topY := curBottom - segH
				if topY < chartTop {
					topY = chartTop
				}
				draw.Draw(img, image.Rect(bx, topY, bx+bw, curBottom), &image.Uniform{styleColors[sIdx]}, image.Point{}, draw.Src)
				curBottom = topY
			}
			if ds.OtherHours[h] > 0 {
				segH := int(math.Round((ds.OtherHours[h] / maxHour) * float64(chartH)))
				if segH < 2 {
					segH = 2
				}
				topY := curBottom - segH
				if topY < chartTop {
					topY = chartTop
				}
				draw.Draw(img, image.Rect(bx, topY, bx+bw, curBottom), &image.Uniform{graphOtherStyleColor}, image.Point{}, draw.Src)
				curBottom = topY
			}
			if combStarts[h] > 0 {
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%d", combStarts[h]), bx+bw/2, curBottom-4, graphTextBright)
			}
		}

		lblCol := graphTextMuted
		if h == 9 {
			lblCol = graphDropGold
		}
		drawFaceCentered(img, f.reg10, formatHourAmPm(h), gridOriginX+h*(cellW+colGap)+cellW/2, chartBottom+16, lblCol)
	}

	// Right-side Playstyle Share Legend box
	legendRect := image.Rect(rightColX, card.Min.Y+42, rightColX+rightColW-6, card.Max.Y-14)
	drawRoundedBox(img, legendRect, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "STYLE SHARE", legendRect.Min.X+10, legendRect.Min.Y+18, graphTextSecondary)

	shortNames := [4]string{"Chill", "ACO", "Fastrun", "LB"}
	for idx, ps := range trackedPlaystyles {
		st := ds.StatsForPlaystyle(ps)
		ly := legendRect.Min.Y + 38 + idx*31
		sw := image.Rect(legendRect.Min.X+10, ly-9, legendRect.Min.X+20, ly+1)
		drawRoundedBox(img, sw, 2, styleColors[idx], nil)
		drawFaceText(img, f.bold11, shortNames[idx], legendRect.Min.X+25, ly, graphTextBright)

		pct := 0.0
		if ds.Combined.TotalRuns > 0 {
			pct = (float64(st.TotalRuns) / float64(ds.Combined.TotalRuns)) * 100.0
		}
		statLine := fmt.Sprintf("%d runs (%.0f%%)", st.TotalRuns, pct)
		drawFaceText(img, f.reg10, statLine, legendRect.Min.X+25, ly+13, graphTextMuted)
	}
}

func drawSingleStyleHourlyProfile(
	img *image.RGBA,
	f graphFonts,
	stats *PlaystyleActivityStats,
	pal playstylePalette,
	card image.Rectangle,
	gridOriginX, cellW, colGap, rightColX, rightColW int,
) {
	singleTitle := fmt.Sprintf("24-Hour %s Activity & Starts", pal.Name)
	drawFaceText(img, f.bold15, singleTitle, card.Min.X+18, card.Min.Y+28, graphTextBright)
	singleTitleW := measureFaceText(f.bold15, singleTitle)
	drawFaceText(img, f.reg11, "Bar height = active contract-hours · Number above bar = contract starts", card.Min.X+18+singleTitleW+14, card.Min.Y+28, graphTextMuted)

	hourLoad, hourStarts := stats.HourTotals()
	maxHour := 0.0
	totalStarts := 0
	busiestHour := 0
	for h := range 24 {
		totalStarts += hourStarts[h]
		if hourLoad[h] > maxHour {
			maxHour = hourLoad[h]
			busiestHour = h
		}
	}

	chartTop := card.Min.Y + 56
	chartBottom := card.Max.Y - 34
	chartH := chartBottom - chartTop

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := chartBottom - int(math.Round(frac*float64(chartH)))
		for x := gridOriginX; x < gridOriginX+24*cellW+23*colGap; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxHour > 0 && frac > 0 {
			lbl := fmt.Sprintf("%.0fh", maxHour*frac)
			if maxHour*frac < 10 {
				lbl = fmt.Sprintf("%.1fh", maxHour*frac)
			}
			drawFaceRight(img, f.reg10, lbl, gridOriginX-8, ly+4, graphTextMuted)
		}
	}

	for h := range 24 {
		bx := gridOriginX + h*(cellW+colGap) + 3
		bw := cellW - 6
		if hourLoad[h] > 0 && maxHour > 0 {
			barH := int(math.Round((hourLoad[h] / maxHour) * float64(chartH)))
			if barH < 3 {
				barH = 3
			}
			topY := chartBottom - barH
			barCol := samplePaletteRamp(pal.Stops, 0.35+0.65*(hourLoad[h]/maxHour))
			drawRoundedBox(img, image.Rect(bx, topY, bx+bw, chartBottom), 4, barCol, nil)
			if hourStarts[h] > 0 {
				lblY := topY - 4
				if lblY < card.Min.Y+44 {
					lblY = card.Min.Y + 44
				}
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%d", hourStarts[h]), bx+bw/2, lblY, graphTextBright)
			}
		}

		lblCol := graphTextMuted
		if h == 9 {
			lblCol = graphDropGold
		}
		drawFaceCentered(img, f.reg10, formatHourAmPm(h), gridOriginX+h*(cellW+colGap)+cellW/2, chartBottom+16, lblCol)
	}

	// Right-side Quick Insights box for this playstyle
	infoRect := image.Rect(rightColX, card.Min.Y+42, rightColX+rightColW-6, card.Max.Y-14)
	drawRoundedBox(img, infoRect, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "INSIGHTS", infoRect.Min.X+10, infoRect.Min.Y+18, pal.Accent)

	knownPct := 0
	if stats.TotalRuns > 0 {
		knownPct = int(math.Round(float64(stats.KnownEndRuns) * 100.0 / float64(stats.TotalRuns)))
	}
	peakHrStr := "—"
	if totalStarts > 0 || maxHour > 0 {
		peakHrStr = formatHourAmPm(busiestHour)
	}

	dayHours, _ := stats.DayTotals()
	bestDay := 0
	for d := 1; d < 7; d++ {
		if dayHours[d] > dayHours[bestDay] {
			bestDay = d
		}
	}
	bestDayStr := "—"
	if stats.TotalRuns > 0 {
		bestDayStr = graphFullDayNames[bestDay]
	}

	lines := []struct {
		k string
		v string
	}{
		{"Peak Hour", peakHrStr},
		{"Busiest Day", bestDayStr},
		{"Recorded End", fmt.Sprintf("%d%% (%d)", knownPct, stats.KnownEndRuns)},
	}
	for idx, item := range lines {
		ly := infoRect.Min.Y + 40 + idx*38
		drawFaceText(img, f.reg10, item.k, infoRect.Min.X+10, ly, graphTextMuted)
		drawFaceText(img, f.bold13, item.v, infoRect.Min.X+10, ly+16, graphTextBright)
	}
}

// RenderContractActivityComparisonGraph renders a 2x2 small-multiples comparison
// of all 4 playstyles' 7-day x 24-hour activity heatmaps on one canvas.
func RenderContractActivityComparisonGraph(ds *ContractActivityDataset) ([]byte, error) {
	f := loadGraphFonts()

	const (
		imgW     = 1160
		imgH     = 690
		outerPad = 20
		gap      = 14
	)

	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{graphBgColor}, image.Point{}, draw.Src)

	// Top title bar
	headerRect := image.Rect(outerPad, outerPad, imgW-outerPad, outerPad+72)
	drawRoundedBox(img, headerRect, 12, graphCardBg, graphCardBorder)
	compTitle := "Contract Activity — Playstyles Comparison"
	scopeFallback := "All Servers"
	if ds.ServerScoped {
		compTitle = "Server Activity — Playstyles Comparison"
		scopeFallback = "This Server"
	}
	windowPrefix := "All-time"
	if strings.TrimSpace(ds.WindowLabel) != "" {
		windowPrefix = strings.TrimSpace(ds.WindowLabel)
		compTitle += " (" + windowPrefix + ")"
	}
	scopeLabel := sanitizeGoFontLabel(ds.ScopeLabel, scopeFallback, 34)
	drawRuneStringBoldAt(img, f.title, f.titleFB, compTitle, headerRect.Min.X+22, headerRect.Min.Y+36, graphTextBright)

	tzLabel := ds.Timezone
	if tzLabel == "" {
		tzLabel = "PT"
	}
	scopeCol := graphTextSecondary
	if ds.ServerScoped {
		scopeCol = graphDropGold
	}
	drawFaceText(img, f.bold13, scopeLabel, headerRect.Min.X+22, headerRect.Min.Y+58, scopeCol)
	scopeW := measureFaceText(f.bold13, scopeLabel)
	sub := fmt.Sprintf(
		" · %s 7-day × 24-hour boosting activity (%s) across %d total runs (%.1f active bot hours)",
		windowPrefix,
		tzLabel,
		ds.Combined.TotalRuns,
		ds.Combined.TotalActiveHours,
	)
	drawFaceText(img, f.subTitle, sub, headerRect.Min.X+22+scopeW, headerRect.Min.Y+58, graphTextMuted)

	panelW := (imgW - outerPad*2 - gap) / 2
	panelH := (imgH - headerRect.Max.Y - outerPad - gap*2) / 2

	for idx, ps := range trackedPlaystyles {
		col := idx % 2
		row := idx / 2
		px := outerPad + col*(panelW+gap)
		py := headerRect.Max.Y + gap + row*(panelH+gap)
		panelRect := image.Rect(px, py, px+panelW, py+panelH)
		drawMiniPlaystylePanel(img, f, ds.StatsForPlaystyle(ps), paletteForPlaystyle(ps, false), tzLabel, panelRect)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func drawMiniPlaystylePanel(
	img *image.RGBA,
	f graphFonts,
	stats *PlaystyleActivityStats,
	pal playstylePalette,
	tzLabel string,
	rect image.Rectangle,
) {
	drawRoundedBox(img, rect, 10, graphCardBg, graphCardBorder)
	stripe := image.Rect(rect.Min.X+12, rect.Min.Y+12, rect.Min.X+17, rect.Min.Y+34)
	drawRoundedBox(img, stripe, 2, pal.Accent, nil)

	drawFaceText(img, f.bold15, pal.Name, rect.Min.X+25, rect.Min.Y+28, graphTextBright)

	peakDay, peakHour, _ := stats.PeakSlot()
	meta := "0 runs"
	if stats.TotalRuns > 0 {
		meta = fmt.Sprintf(
			"%d runs · %.1fh · Peak %s %s %s",
			stats.TotalRuns,
			stats.TotalActiveHours,
			graphDayNames[peakDay],
			formatHourAmPm(peakHour),
			tzLabel,
		)
	}
	drawFaceRight(img, f.reg11, meta, rect.Max.X-14, rect.Min.Y+28, graphTextSecondary)

	const (
		cellW  = 19
		cellH  = 23
		colGap = 2
		rowGap = 3
	)
	gridX := rect.Min.X + 46
	gridY := rect.Min.Y + 58

	maxVal := 0.0
	for d := range 7 {
		for h := range 24 {
			if stats.ActiveHours[d][h] > maxVal {
				maxVal = stats.ActiveHours[d][h]
			}
		}
	}

	col9X := gridX + 9*(cellW+colGap)
	drawRoundedBox(img, image.Rect(col9X-1, gridY-16, col9X+cellW+1, gridY+7*cellH+6*rowGap+2), 3, graphDropColTint, nil)

	for h := range 24 {
		cx := gridX + h*(cellW+colGap) + cellW/2
		if h == 9 {
			drawFaceCentered(img, f.bold11, "9a", cx, gridY-4, graphDropGold)
		} else if h%3 == 0 {
			drawFaceCentered(img, f.reg10, formatHourAmPm(h), cx, gridY-4, graphTextMuted)
		}
	}

	for d := range 7 {
		ry := gridY + d*(cellH+rowGap)
		drawFaceText(img, f.reg11, graphDayNames[d], rect.Min.X+12, ry+cellH/2+4, graphTextSecondary)
		for h := range 24 {
			cx := gridX + h*(cellW+colGap)
			cRect := image.Rect(cx, ry, cx+cellW, ry+cellH)
			v := stats.ActiveHours[d][h]
			if v <= 0 || maxVal <= 0 {
				drawRoundedBox(img, cRect, 3, graphCellZeroBg, graphCellZeroBorder)
				continue
			}
			fill := samplePaletteRamp(pal.Stops, v/maxVal)
			drawRoundedBox(img, cRect, 3, fill, nil)
		}
	}
}
