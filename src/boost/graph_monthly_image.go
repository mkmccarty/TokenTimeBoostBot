package boost

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

var (
	orderCategoryColors = [orderCategoryCount]color.RGBA{
		{R: 0x64, G: 0x74, B: 0x8B, A: 255}, // Sign-up (Slate)
		{R: 0x10, G: 0xB9, B: 0x81, A: 255}, // TVal (Emerald)
		{R: 0x38, G: 0xBD, B: 0xF8, A: 255}, // ELR (Sky Cyan)
		{R: 0xF5, G: 0xC4, B: 0x31, A: 255}, // TE / Fuzzy (Gold)
		{R: 0xA8, G: 0x55, B: 0xF7, A: 255}, // IHR / Fuzzy (Violet)
		{R: 0xF4, G: 0x72, B: 0xB6, A: 255}, // Custom (Pink)
		{R: 0x94, G: 0xA3, B: 0xB8, A: 255}, // Other
	}

	tokenCategoryColors = [tokenCategoryCount]color.RGBA{
		{R: 0x64, G: 0x74, B: 0x8B, A: 255}, // User Ask (Slate)
		{R: 0x38, G: 0xBD, B: 0xF8, A: 255}, // 4-Token (Cyan)
		{R: 0x34, G: 0xD3, B: 0x99, A: 255}, // 6-Token (Green)
		{R: 0xFB, G: 0x92, B: 0x3C, A: 255}, // 8-Token (Orange)
		{R: 0xA8, G: 0x55, B: 0xF7, A: 255}, // Dynamic (Purple)
		{R: 0xF5, G: 0xC4, B: 0x31, A: 255}, // Threshold (Gold)
	}

	roleMainColor   = color.RGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255}
	roleAltColor    = color.RGBA{R: 0xA8, G: 0x55, B: 0xF7, A: 255}
	roleHelperColor = color.RGBA{R: 0x34, G: 0xD3, B: 0x99, A: 255}
	coordGoldColor  = color.RGBA{R: 0xF5, G: 0xC4, B: 0x31, A: 255}
)

type headerKPI struct {
	label string
	value string
	col   color.RGBA
}

func drawFilledCircle(img *image.RGBA, cx, cy, radius int, col color.RGBA) {
	rSq := radius * radius
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if dx*dx+dy*dy <= rSq {
				img.Set(cx+dx, cy+dy, col)
			}
		}
	}
}

func drawThickSegment(img *image.RGBA, x0, y0, x1, y1, radius int, col color.RGBA) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	steps := int(math.Ceil(math.Hypot(dx, dy)))
	if steps < 1 {
		drawFilledCircle(img, x0, y0, radius, col)
		return
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		px := int(math.Round(float64(x0) + dx*t))
		py := int(math.Round(float64(y0) + dy*t))
		drawFilledCircle(img, px, py, radius, col)
	}
}

func drawMonthlyHeaderCard(
	img *image.RGBA,
	f graphFonts,
	rect image.Rectangle,
	accent color.RGBA,
	title string,
	serverScoped bool,
	scopeRaw string,
	subDetail string,
	kpis []headerKPI,
) {
	drawRoundedBox(img, rect, 12, graphCardBg, graphCardBorder)
	stripeRect := image.Rect(rect.Min.X+14, rect.Min.Y+16, rect.Min.X+20, rect.Max.Y-16)
	drawRoundedBox(img, stripeRect, 3, accent, nil)

	drawRuneStringBoldAt(img, f.title, f.titleFB, title, rect.Min.X+32, rect.Min.Y+42, graphTextBright)

	fallback := "All Servers"
	if serverScoped {
		fallback = "This Server"
	}
	scopeLabel := sanitizeGoFontLabel(scopeRaw, fallback, 28)
	scopeCol := graphTextSecondary
	if serverScoped {
		scopeCol = accent
	}
	const (
		kpiW   = 118
		kpiH   = 62
		kpiGap = 8
	)
	kpiStartX := rect.Max.X - 16 - (len(kpis)*kpiW + (len(kpis)-1)*kpiGap)

	scopeX := rect.Min.X + 32
	drawFaceText(img, f.bold13, scopeLabel, scopeX, rect.Min.Y+70, scopeCol)
	scopeW := measureFaceText(f.bold13, scopeLabel)
	availSubW := kpiStartX - 14 - (scopeX + scopeW)
	fullSub := " · " + subDetail
	for len(fullSub) > 6 && measureFaceText(f.subTitle, fullSub) > availSubW {
		r := []rune(fullSub)
		fullSub = string(r[:len(r)-2]) + "…"
	}
	drawFaceText(img, f.subTitle, fullSub, scopeX+scopeW, rect.Min.Y+70, graphTextMuted)

	kpiY := rect.Min.Y + 15
	for i, k := range kpis {
		kx := kpiStartX + i*(kpiW+kpiGap)
		kr := image.Rect(kx, kpiY, kx+kpiW, kpiY+kpiH)
		drawRoundedBox(img, kr, 8, graphSubCardBg, graphCardBorder)
		drawFaceCentered(img, f.reg10, k.label, kx+kpiW/2, kpiY+21, graphTextMuted)
		drawFaceCentered(img, f.bold15, k.value, kx+kpiW/2, kpiY+46, k.col)
	}
}

func monthSlotGeometry(plotLeft, plotRight, count int) (slotW int, barW int) {
	if count < 1 {
		count = 1
	}
	w := plotRight - plotLeft
	slotW = w / count
	barW = int(math.Round(float64(slotW) * 0.58))
	if barW > 52 {
		barW = 52
	}
	if barW < 14 {
		barW = 14
	}
	return slotW, barW
}

func formatMonthAxisTick(b MonthlyBucket, totalMonths int) string {
	if totalMonths > 13 {
		return fmt.Sprintf("%d/%02d", int(b.Month), b.Year%100)
	}
	return b.ShortLabel
}

func drawEmptyPlotNotice(img *image.RGBA, f graphFonts, plotLeft, plotRight, top, bottom int, msg string) {
	cy := (top + bottom) / 2
	cx := (plotLeft + plotRight) / 2
	drawFaceCentered(img, f.bold13, msg, cx, cy, graphTextMuted)
}

func formatSharePct(part, total int) string {
	if total <= 0 || part <= 0 {
		return "0%"
	}
	pct := float64(part) * 100.0 / float64(total)
	if pct < 1.0 {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", pct)
}

func monthlySpanSubtitle(ds *MonthlyAnalyticsDataset, suffix string) string {
	if len(ds.Months) == 0 {
		return suffix
	}
	first := ds.Months[0]
	last := ds.Months[len(ds.Months)-1]
	span := first.ShortLabel
	if first.Key != last.Key {
		span = first.ShortLabel + " – " + last.ShortLabel
	}
	return span + " · " + suffix
}

// 1. RenderMonthlyVolumeGraph renders Monthly Contract Runs & Playstyle Share.
func RenderMonthlyVolumeGraph(ds *MonthlyAnalyticsDataset) ([]byte, error) {
	f := loadGraphFonts()
	accent := color.RGBA{R: 0xF5, G: 0xC4, B: 0x31, A: 255}

	const (
		imgW     = 1160
		imgH     = 768
		outerPad = 22
		cardW    = imgW - outerPad*2
	)
	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{graphBgColor}, image.Point{}, draw.Src)

	peakMonth := "—"
	maxMonthRuns := 0
	var styleTotals [4]int
	for _, m := range ds.Months {
		if m.TotalRuns > maxMonthRuns {
			maxMonthRuns = m.TotalRuns
			peakMonth = fmt.Sprintf("%s (%d)", m.ShortLabel, m.TotalRuns)
		}
		for s := range 4 {
			styleTotals[s] += m.StyleCounts[s]
		}
	}
	avgPerMonth := "0"
	if len(ds.Months) > 0 {
		avgPerMonth = fmt.Sprintf("%.1f", float64(ds.TotalRuns)/float64(len(ds.Months)))
	}

	title := "Monthly Volume & Playstyle Mix"
	if ds.ServerScoped {
		title = "Server Monthly Volume & Playstyle Mix"
	}
	headerRect := image.Rect(outerPad, outerPad, outerPad+cardW, outerPad+92)
	drawMonthlyHeaderCard(img, f, headerRect, accent, title, ds.ServerScoped, ds.ScopeLabel,
		monthlySpanSubtitle(ds, fmt.Sprintf("Contract runs grouped by start month (%s)", ds.Timezone)),
		[]headerKPI{
			{"TOTAL RUNS", fmt.Sprintf("%d", ds.TotalRuns), graphTextBright},
			{"MONTHS", fmt.Sprintf("%d", len(ds.Months)), graphTextSecondary},
			{"PEAK MONTH", peakMonth, graphDropGold},
			{"AVG / MONTH", avgPerMonth, accent},
		},
	)

	// Top Card: Stacked Volume Bar Chart
	topCard := image.Rect(outerPad, headerRect.Max.Y+14, outerPad+cardW, headerRect.Max.Y+14+358)
	drawRoundedBox(img, topCard, 12, graphCardBg, graphCardBorder)

	tTitle := "Monthly Contract Runs by Playstyle"
	drawFaceText(img, f.bold15, tTitle, topCard.Min.X+18, topCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Stacked run counts per calendar month · Number above bar = monthly total",
		topCard.Min.X+18+measureFaceText(f.bold15, tTitle)+14, topCard.Min.Y+28, graphTextMuted)

	plotLeft := topCard.Min.X + 64
	plotRight := topCard.Max.X - 166
	chartTop := topCard.Min.Y + 58
	chartBottom := topCard.Max.Y - 34
	chartH := chartBottom - chartTop

	styleColors := [4]color.RGBA{
		paletteForPlaystyle(ContractPlaystyleChill, false).Accent,
		paletteForPlaystyle(ContractPlaystyleACOCooperative, false).Accent,
		paletteForPlaystyle(ContractPlaystyleFastrun, false).Accent,
		paletteForPlaystyle(ContractPlaystyleLeaderboard, false).Accent,
	}

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := chartBottom - int(math.Round(frac*float64(chartH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxMonthRuns > 0 && frac > 0 {
			drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f", float64(maxMonthRuns)*frac), plotLeft-8, ly+4, graphTextMuted)
		}
	}

	if len(ds.Months) == 0 || maxMonthRuns == 0 {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, chartTop, chartBottom, "No contract runs recorded yet")
	} else {
		slotW, barW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			bx := cx - barW/2
			curBottom := chartBottom
			for sIdx := range 4 {
				cnt := m.StyleCounts[sIdx]
				if cnt <= 0 {
					continue
				}
				segH := int(math.Round((float64(cnt) / float64(maxMonthRuns)) * float64(chartH)))
				if segH < 2 {
					segH = 2
				}
				topY := max(chartTop, curBottom-segH)
				draw.Draw(img, image.Rect(bx, topY, bx+barW, curBottom), &image.Uniform{styleColors[sIdx]}, image.Point{}, draw.Src)
				curBottom = topY
			}
			if m.OtherRuns > 0 {
				segH := max(2, int(math.Round((float64(m.OtherRuns)/float64(maxMonthRuns))*float64(chartH))))
				topY := max(chartTop, curBottom-segH)
				draw.Draw(img, image.Rect(bx, topY, bx+barW, curBottom), &image.Uniform{graphOtherStyleColor}, image.Point{}, draw.Src)
				curBottom = topY
			}
			if m.TotalRuns > 0 {
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%d", m.TotalRuns), cx, curBottom-5, graphTextBright)
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, chartBottom+16, graphTextSecondary)
		}
	}

	// Right-side Legend on Top Card
	legRect := image.Rect(plotRight+14, topCard.Min.Y+46, topCard.Max.X-16, topCard.Max.Y-18)
	drawRoundedBox(img, legRect, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "ALL-TIME TOTALS", legRect.Min.X+10, legRect.Min.Y+20, graphTextSecondary)
	names := [4]string{"Chill", "ACO Coop", "Fastrun", "Leaderboard"}
	for sIdx := range 4 {
		ly := legRect.Min.Y + 46 + sIdx*56
		drawRoundedBox(img, image.Rect(legRect.Min.X+10, ly-9, legRect.Min.X+20, ly+1), 2, styleColors[sIdx], nil)
		drawFaceText(img, f.bold11, names[sIdx], legRect.Min.X+26, ly, graphTextBright)
		drawFaceText(img, f.reg11, fmt.Sprintf("%d runs (%s)", styleTotals[sIdx], formatSharePct(styleTotals[sIdx], ds.TotalRuns)), legRect.Min.X+26, ly+16, graphTextMuted)
	}

	// Bottom Card: 100% Share Composition Strip
	botCard := image.Rect(outerPad, topCard.Max.Y+14, outerPad+cardW, imgH-outerPad)
	drawRoundedBox(img, botCard, 12, graphCardBg, graphCardBorder)

	bTitle := "Monthly Playstyle Share (100% Normalized)"
	drawFaceText(img, f.bold15, bTitle, botCard.Min.X+18, botCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Relative playstyle proportion each month regardless of total volume",
		botCard.Min.X+18+measureFaceText(f.bold15, bTitle)+14, botCard.Min.Y+28, graphTextMuted)

	bTop := botCard.Min.Y + 48
	bBottom := botCard.Max.Y - 32
	bH := bBottom - bTop

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := bBottom - int(math.Round(frac*float64(bH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f%%", frac*100), plotLeft-8, ly+4, graphTextMuted)
	}

	if len(ds.Months) == 0 || ds.TotalRuns == 0 {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, bTop, bBottom, "No playstyle share data yet")
	} else {
		slotW, barW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			bx := cx - barW/2
			if m.TotalRuns > 0 {
				curBottom := bBottom
				for sIdx := range 4 {
					cnt := m.StyleCounts[sIdx]
					if cnt <= 0 {
						continue
					}
					segH := int(math.Round((float64(cnt) / float64(m.TotalRuns)) * float64(bH)))
					if segH < 2 {
						segH = 2
					}
					topY := max(bTop, curBottom-segH)
					draw.Draw(img, image.Rect(bx, topY, bx+barW, curBottom), &image.Uniform{styleColors[sIdx]}, image.Point{}, draw.Src)
					curBottom = topY
				}
				if m.OtherRuns > 0 && curBottom > bTop {
					draw.Draw(img, image.Rect(bx, bTop, bx+barW, curBottom), &image.Uniform{graphOtherStyleColor}, image.Point{}, draw.Src)
				}
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, bBottom+16, graphTextSecondary)
		}
	}

	// Bottom-right Insights box
	bInfo := image.Rect(plotRight+14, botCard.Min.Y+44, botCard.Max.X-16, botCard.Max.Y-16)
	drawRoundedBox(img, bInfo, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "LATEST MONTH", bInfo.Min.X+10, bInfo.Min.Y+20, accent)
	latestName := "—"
	latestDom := "—"
	if len(ds.Months) > 0 {
		lm := ds.Months[len(ds.Months)-1]
		latestName = fmt.Sprintf("%s (%d runs)", lm.ShortLabel, lm.TotalRuns)
		bestIdx := 0
		for sIdx := 1; sIdx < 4; sIdx++ {
			if lm.StyleCounts[sIdx] > lm.StyleCounts[bestIdx] {
				bestIdx = sIdx
			}
		}
		if lm.TotalRuns > 0 && lm.StyleCounts[bestIdx] > 0 {
			pct := float64(lm.StyleCounts[bestIdx]) * 100.0 / float64(lm.TotalRuns)
			latestDom = fmt.Sprintf("%s (%.0f%%)", names[bestIdx], pct)
		}
	}
	drawFaceText(img, f.reg10, "Recent Activity", bInfo.Min.X+10, bInfo.Min.Y+46, graphTextMuted)
	drawFaceText(img, f.bold13, latestName, bInfo.Min.X+10, bInfo.Min.Y+63, graphTextBright)
	drawFaceText(img, f.reg10, "Top Playstyle", bInfo.Min.X+10, bInfo.Min.Y+94, graphTextMuted)
	drawFaceText(img, f.bold13, latestDom, bInfo.Min.X+10, bInfo.Min.Y+111, graphTextBright)

	return encodePNG(img)
}

// 2. RenderMonthlySpeedGraph renders Boosting Speed (Median + IQR) & Token Velocity for Fastrun & Leaderboard.
func RenderMonthlySpeedGraph(ds *MonthlyAnalyticsDataset) ([]byte, error) {
	f := loadGraphFonts()
	frCol := paletteForPlaystyle(ContractPlaystyleFastrun, false).Accent
	lbCol := paletteForPlaystyle(ContractPlaystyleLeaderboard, false).Accent
	frBandCol := color.RGBA{R: 0x66, G: 0x3A, B: 0x18, A: 255}
	lbBandCol := color.RGBA{R: 0x66, G: 0x24, B: 0x28, A: 255}

	const (
		imgW     = 1160
		imgH     = 768
		outerPad = 22
		cardW    = imgW - outerPad*2
	)
	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{graphBgColor}, image.Point{}, draw.Src)

	frMedStr := "—"
	if ds.AllFastrunQuant.Count > 0 {
		frMedStr = fmt.Sprintf("%.0fm", ds.AllFastrunQuant.MedianMin)
	}
	lbMedStr := "—"
	if ds.AllLBQuant.Count > 0 {
		lbMedStr = fmt.Sprintf("%.0fm", ds.AllLBQuant.MedianMin)
	}

	title := "Boosting Speed & Token Velocity"
	if ds.ServerScoped {
		title = "Server Boosting Speed & Token Velocity"
	}
	headerRect := image.Rect(outerPad, outerPad, outerPad+cardW, outerPad+92)
	drawMonthlyHeaderCard(img, f, headerRect, frCol, title, ds.ServerScoped, ds.ScopeLabel,
		monthlySpanSubtitle(ds, "Fastrun & Leaderboard only"),
		[]headerKPI{
			{"FASTRUN MEDIAN", frMedStr, frCol},
			{"LB MEDIAN", lbMedStr, lbCol},
			{"TOKENS LOGGED", fmt.Sprintf("%d", ds.TotalSpeedTokens), graphDropGold},
			{"FR + LB RUNS", fmt.Sprintf("%d", ds.TotalFastrunRuns+ds.TotalLBRuns), graphTextBright},
		},
	)

	// Top Card: Median & IQR (P25-P75) Boosting Duration
	topCard := image.Rect(outerPad, headerRect.Max.Y+14, outerPad+cardW, headerRect.Max.Y+14+358)
	drawRoundedBox(img, topCard, 12, graphCardBg, graphCardBorder)

	tTitle := "Boosting Phase Duration — Median & P25–P75 Spread"
	drawFaceText(img, f.bold15, tTitle, topCard.Min.X+18, topCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Minutes from start to final boost (lower = faster) · Shaded bar = P25–P75 IQR",
		topCard.Min.X+18+measureFaceText(f.bold15, tTitle)+14, topCard.Min.Y+28, graphTextMuted)

	plotLeft := topCard.Min.X + 64
	plotRight := topCard.Max.X - 166
	chartTop := topCard.Min.Y + 58
	chartBottom := topCard.Max.Y - 34
	chartH := chartBottom - chartTop

	maxMin := 0.0
	for _, m := range ds.Months {
		if m.FastrunQuantiles.P75Min > maxMin {
			maxMin = m.FastrunQuantiles.P75Min
		}
		if m.LBQuantiles.P75Min > maxMin {
			maxMin = m.LBQuantiles.P75Min
		}
	}
	maxMin = math.Ceil(maxMin*1.15/10.0) * 10.0
	if maxMin < 20 && (ds.AllFastrunQuant.Count > 0 || ds.AllLBQuant.Count > 0) {
		maxMin = 20
	}

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := chartBottom - int(math.Round(frac*float64(chartH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxMin > 0 && frac > 0 {
			drawFaceRight(img, f.reg10, fmt.Sprintf("%.0fm", maxMin*frac), plotLeft-8, ly+4, graphTextMuted)
		}
	}

	if len(ds.Months) == 0 || (ds.AllFastrunQuant.Count == 0 && ds.AllLBQuant.Count == 0) {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, chartTop, chartBottom, "No recorded Fastrun or Leaderboard completion times yet")
	} else {
		slotW, groupW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		subW := max(8, (groupW-4)/2)

		var prevFRX, prevFRY int
		var prevLBX, prevLBY int
		hasPrevFR, hasPrevLB := false, false

		yForMin := func(mins float64) int {
			clamped := math.Max(0, math.Min(maxMin, mins))
			return chartBottom - int(math.Round((clamped/maxMin)*float64(chartH)))
		}

		// Draw IQR capsules first, then connecting lines & median dots on top
		type pt struct {
			x, y   int
			topBox int
			med    float64
			ok     bool
		}
		frPts := make([]pt, len(ds.Months))
		lbPts := make([]pt, len(ds.Months))

		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			frX := cx - subW/2 - 2
			lbX := cx + subW/2 + 2

			if m.FastrunQuantiles.Count > 0 {
				y25 := yForMin(m.FastrunQuantiles.P25Min)
				y75 := yForMin(m.FastrunQuantiles.P75Min)
				if y25-y75 < 6 {
					mid := (y25 + y75) / 2
					y75 = mid - 3
					y25 = mid + 3
				}
				drawRoundedBox(img, image.Rect(frX-subW/2, y75, frX+subW/2, y25), 3, frBandCol, frCol)
				frPts[i] = pt{x: frX, y: yForMin(m.FastrunQuantiles.MedianMin), topBox: y75, med: m.FastrunQuantiles.MedianMin, ok: true}
			}
			if m.LBQuantiles.Count > 0 {
				y25 := yForMin(m.LBQuantiles.P25Min)
				y75 := yForMin(m.LBQuantiles.P75Min)
				if y25-y75 < 6 {
					mid := (y25 + y75) / 2
					y75 = mid - 3
					y25 = mid + 3
				}
				drawRoundedBox(img, image.Rect(lbX-subW/2, y75, lbX+subW/2, y25), 3, lbBandCol, lbCol)
				lbPts[i] = pt{x: lbX, y: yForMin(m.LBQuantiles.MedianMin), topBox: y75, med: m.LBQuantiles.MedianMin, ok: true}
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, chartBottom+16, graphTextSecondary)
		}

		for i := range ds.Months {
			if frPts[i].ok {
				if hasPrevFR {
					drawThickSegment(img, prevFRX, prevFRY, frPts[i].x, frPts[i].y, 1, frCol)
				}
				prevFRX, prevFRY, hasPrevFR = frPts[i].x, frPts[i].y, true
			}
			if lbPts[i].ok {
				if hasPrevLB {
					drawThickSegment(img, prevLBX, prevLBY, lbPts[i].x, lbPts[i].y, 1, lbCol)
				}
				prevLBX, prevLBY, hasPrevLB = lbPts[i].x, lbPts[i].y, true
			}
		}
		for i := range ds.Months {
			if frPts[i].ok {
				drawFilledCircle(img, frPts[i].x, frPts[i].y, 4, frCol)
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%.0fm", frPts[i].med), frPts[i].x, max(chartTop-4, frPts[i].topBox-5), frCol)
			}
			if lbPts[i].ok {
				drawFilledCircle(img, lbPts[i].x, lbPts[i].y, 4, lbCol)
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%.0fm", lbPts[i].med), lbPts[i].x, max(chartTop-4, lbPts[i].topBox-5), lbCol)
			}
		}
	}

	// Right-side Legend on Top Card
	legRect := image.Rect(plotRight+14, topCard.Min.Y+46, topCard.Max.X-16, topCard.Max.Y-18)
	drawRoundedBox(img, legRect, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "SPEED SUMMARY", legRect.Min.X+10, legRect.Min.Y+20, graphTextSecondary)

	drawRoundedBox(img, image.Rect(legRect.Min.X+10, legRect.Min.Y+38, legRect.Min.X+20, legRect.Min.Y+48), 2, frCol, nil)
	drawFaceText(img, f.bold11, "Fastrun", legRect.Min.X+26, legRect.Min.Y+47, graphTextBright)
	frDetail := fmt.Sprintf("%d runs (%d timed)", ds.TotalFastrunRuns, ds.AllFastrunQuant.Count)
	drawFaceText(img, f.reg10, frDetail, legRect.Min.X+10, legRect.Min.Y+64, graphTextMuted)
	if ds.AllFastrunQuant.Count > 0 {
		drawFaceText(img, f.reg10, fmt.Sprintf("IQR %.0f–%.0fm", ds.AllFastrunQuant.P25Min, ds.AllFastrunQuant.P75Min), legRect.Min.X+10, legRect.Min.Y+79, frCol)
	}

	drawRoundedBox(img, image.Rect(legRect.Min.X+10, legRect.Min.Y+110, legRect.Min.X+20, legRect.Min.Y+120), 2, lbCol, nil)
	drawFaceText(img, f.bold11, "Leaderboard", legRect.Min.X+26, legRect.Min.Y+119, graphTextBright)
	lbDetail := fmt.Sprintf("%d runs (%d timed)", ds.TotalLBRuns, ds.AllLBQuant.Count)
	drawFaceText(img, f.reg10, lbDetail, legRect.Min.X+10, legRect.Min.Y+136, graphTextMuted)
	if ds.AllLBQuant.Count > 0 {
		drawFaceText(img, f.reg10, fmt.Sprintf("IQR %.0f–%.0fm", ds.AllLBQuant.P25Min, ds.AllLBQuant.P75Min), legRect.Min.X+10, legRect.Min.Y+151, lbCol)
	}

	// Bottom Card: Token Volume & Velocity (Tokens / Min / Player)
	botCard := image.Rect(outerPad, topCard.Max.Y+14, outerPad+cardW, imgH-outerPad)
	drawRoundedBox(img, botCard, 12, graphCardBg, graphCardBorder)

	bTitle := "Monthly Token Volume & Velocity (Fastrun + Leaderboard)"
	drawFaceText(img, f.bold15, bTitle, botCard.Min.X+18, botCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Bars = total tokens logged · Dots = avg tokens/min/player",
		botCard.Min.X+18+measureFaceText(f.bold15, bTitle)+14, botCard.Min.Y+28, graphTextMuted)

	bTop := botCard.Min.Y + 52
	bBottom := botCard.Max.Y - 32
	bH := bBottom - bTop

	maxToks := 0
	maxTPM := 0.0
	var overallFRSum, overallLBSum float64
	var overallFRCnt, overallLBCnt int
	for _, m := range ds.Months {
		if m.SpeedTokensLogged > maxToks {
			maxToks = m.SpeedTokensLogged
		}
		if m.FastrunTPMCount > 0 {
			avg := m.FastrunTPMSum / float64(m.FastrunTPMCount)
			if avg > maxTPM {
				maxTPM = avg
			}
			overallFRSum += m.FastrunTPMSum
			overallFRCnt += m.FastrunTPMCount
		}
		if m.LBTPMCount > 0 {
			avg := m.LBTPMSum / float64(m.LBTPMCount)
			if avg > maxTPM {
				maxTPM = avg
			}
			overallLBSum += m.LBTPMSum
			overallLBCnt += m.LBTPMCount
		}
	}
	if maxTPM > 0 {
		maxTPM *= 1.2
	}

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := bBottom - int(math.Round(frac*float64(bH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxToks > 0 && frac > 0 {
			drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f", float64(maxToks)*frac), plotLeft-8, ly+4, graphTextMuted)
		}
	}

	if len(ds.Months) == 0 || (maxToks == 0 && maxTPM == 0) {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, bTop, bBottom, "No Fastrun or Leaderboard token log entries yet")
	} else {
		slotW, barW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		tokBarCol := color.RGBA{R: 0x3B, G: 0x42, B: 0x54, A: 255}
		type velPt struct {
			x, y int
			ok   bool
		}
		frVelPts := make([]velPt, len(ds.Months))
		lbVelPts := make([]velPt, len(ds.Months))

		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			bx := cx - barW/2
			if m.SpeedTokensLogged > 0 && maxToks > 0 {
				bh := max(3, int(math.Round((float64(m.SpeedTokensLogged)/float64(maxToks))*float64(bH))))
				drawRoundedBox(img, image.Rect(bx, bBottom-bh, bx+barW, bBottom), 4, tokBarCol, graphCardBorder)
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%d", m.SpeedTokensLogged), cx, bBottom-bh-4, graphTextSecondary)
			}
			if maxTPM > 0 {
				if m.FastrunTPMCount > 0 {
					avg := m.FastrunTPMSum / float64(m.FastrunTPMCount)
					py := bBottom - int(math.Round((avg/maxTPM)*float64(bH)))
					frVelPts[i] = velPt{x: cx - 5, y: py, ok: true}
				}
				if m.LBTPMCount > 0 {
					avg := m.LBTPMSum / float64(m.LBTPMCount)
					py := bBottom - int(math.Round((avg/maxTPM)*float64(bH)))
					lbVelPts[i] = velPt{x: cx + 5, y: py, ok: true}
				}
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, bBottom+16, graphTextSecondary)
		}

		var pFRX, pFRY, pLBX, pLBY int
		hasFRV, hasLBV := false, false
		for i := range ds.Months {
			if frVelPts[i].ok {
				if hasFRV {
					drawThickSegment(img, pFRX, pFRY, frVelPts[i].x, frVelPts[i].y, 1, frCol)
				}
				pFRX, pFRY, hasFRV = frVelPts[i].x, frVelPts[i].y, true
			}
			if lbVelPts[i].ok {
				if hasLBV {
					drawThickSegment(img, pLBX, pLBY, lbVelPts[i].x, lbVelPts[i].y, 1, lbCol)
				}
				pLBX, pLBY, hasLBV = lbVelPts[i].x, lbVelPts[i].y, true
			}
		}
		for i := range ds.Months {
			if frVelPts[i].ok {
				drawFilledCircle(img, frVelPts[i].x, frVelPts[i].y, 5, graphTextDarkInk)
				drawFilledCircle(img, frVelPts[i].x, frVelPts[i].y, 3, frCol)
			}
			if lbVelPts[i].ok {
				drawFilledCircle(img, lbVelPts[i].x, lbVelPts[i].y, 5, graphTextDarkInk)
				drawFilledCircle(img, lbVelPts[i].x, lbVelPts[i].y, 3, lbCol)
			}
		}
	}

	bInfo := image.Rect(plotRight+14, botCard.Min.Y+44, botCard.Max.X-16, botCard.Max.Y-16)
	drawRoundedBox(img, bInfo, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "AVG TOK/MIN/PLR", bInfo.Min.X+10, bInfo.Min.Y+20, graphDropGold)
	frVel := "—"
	if overallFRCnt > 0 {
		frVel = fmt.Sprintf("%.3f / min", overallFRSum/float64(overallFRCnt))
	}
	lbVel := "—"
	if overallLBCnt > 0 {
		lbVel = fmt.Sprintf("%.3f / min", overallLBSum/float64(overallLBCnt))
	}
	drawFaceText(img, f.reg10, "Fastrun Velocity", bInfo.Min.X+10, bInfo.Min.Y+46, graphTextMuted)
	drawFaceText(img, f.bold13, frVel, bInfo.Min.X+10, bInfo.Min.Y+63, frCol)
	drawFaceText(img, f.reg10, "Leaderboard Velocity", bInfo.Min.X+10, bInfo.Min.Y+94, graphTextMuted)
	drawFaceText(img, f.bold13, lbVel, bInfo.Min.X+10, bInfo.Min.Y+111, lbCol)

	return encodePNG(img)
}

// 3. RenderMonthlyStrategyGraph renders Monthly Boost Order & Token Strategy Evolution.
func RenderMonthlyStrategyGraph(ds *MonthlyAnalyticsDataset) ([]byte, error) {
	f := loadGraphFonts()
	accent := color.RGBA{R: 0xA8, G: 0x55, B: 0xF7, A: 255}

	const (
		imgW     = 1160
		imgH     = 768
		outerPad = 22
		cardW    = imgW - outerPad*2
	)
	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{graphBgColor}, image.Point{}, draw.Src)

	topOrderStr := "—"
	bestOrdIdx := 0
	for c := 1; c < int(orderCategoryCount); c++ {
		if ds.TotalOrderCounts[c] > ds.TotalOrderCounts[bestOrdIdx] {
			bestOrdIdx = c
		}
	}
	if ds.TotalRuns > 0 && ds.TotalOrderCounts[bestOrdIdx] > 0 {
		topOrderStr = boostOrderCategoryLabels[bestOrdIdx]
	}

	bankerPctStr := "0%"
	dynThreshPctStr := "0%"
	if ds.TotalRuns > 0 {
		bankerPctStr = fmt.Sprintf("%.0f%%", float64(ds.TotalBankerRuns)*100.0/float64(ds.TotalRuns))
		dt := ds.TotalTokenCounts[TokenCatDynamic] + ds.TotalTokenCounts[TokenCatThreshold]
		dynThreshPctStr = fmt.Sprintf("%.0f%%", float64(dt)*100.0/float64(ds.TotalRuns))
	}
	avgAskStr := "—"
	if ds.OverallWantedCnt > 0 {
		avgAskStr = fmt.Sprintf("%.1f tok", float64(ds.OverallWantedSum)/float64(ds.OverallWantedCnt))
	}

	title := "Boost Order & Token Strategy"
	if ds.ServerScoped {
		title = "Server Boost Order & Token Strategy"
	}
	headerRect := image.Rect(outerPad, outerPad, outerPad+cardW, outerPad+92)
	drawMonthlyHeaderCard(img, f, headerRect, accent, title, ds.ServerScoped, ds.ScopeLabel,
		monthlySpanSubtitle(ds, "Evolution of boost ordering & token rules by month"),
		[]headerKPI{
			{"TOP ORDER", topOrderStr, orderCategoryColors[bestOrdIdx]},
			{"BANKER SHARE", bankerPctStr, graphDropGold},
			{"DYN + THRESH", dynThreshPctStr, accent},
			{"AVG TOKEN ASK", avgAskStr, graphTextBright},
		},
	)

	plotLeft := outerPad + 64
	plotRight := outerPad + cardW - 166

	// Top Card: Boost Order 100% Stacked Share
	topCard := image.Rect(outerPad, headerRect.Max.Y+14, outerPad+cardW, headerRect.Max.Y+14+336)
	drawRoundedBox(img, topCard, 12, graphCardBg, graphCardBorder)

	tTitle := "Boost Ordering Meta by Month (100% Share)"
	drawFaceText(img, f.bold15, tTitle, topCard.Min.X+18, topCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Uses initial boost order before any time-threshold fallback",
		topCard.Min.X+18+measureFaceText(f.bold15, tTitle)+14, topCard.Min.Y+28, graphTextMuted)

	tTop := topCard.Min.Y + 48
	tBottom := topCard.Max.Y - 32
	tH := tBottom - tTop

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := tBottom - int(math.Round(frac*float64(tH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f%%", frac*100), plotLeft-8, ly+4, graphTextMuted)
	}

	if len(ds.Months) == 0 || ds.TotalRuns == 0 {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, tTop, tBottom, "No boost order history recorded yet")
	} else {
		slotW, barW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			bx := cx - barW/2
			if m.TotalRuns > 0 {
				curBottom := tBottom
				for cIdx := range int(orderCategoryCount) {
					cnt := m.OrderCounts[cIdx]
					if cnt <= 0 {
						continue
					}
					segH := max(2, int(math.Round((float64(cnt)/float64(m.TotalRuns))*float64(tH))))
					topY := max(tTop, curBottom-segH)
					draw.Draw(img, image.Rect(bx, topY, bx+barW, curBottom), &image.Uniform{orderCategoryColors[cIdx]}, image.Point{}, draw.Src)
					curBottom = topY
				}
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, tBottom+16, graphTextSecondary)
		}
	}

	legTop := image.Rect(plotRight+14, topCard.Min.Y+42, topCard.Max.X-16, topCard.Max.Y-16)
	drawRoundedBox(img, legTop, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "ORDER SHARE", legTop.Min.X+10, legTop.Min.Y+18, graphTextSecondary)
	for cIdx := range int(orderCategoryCount) {
		ly := legTop.Min.Y + 37 + cIdx*35
		drawRoundedBox(img, image.Rect(legTop.Min.X+10, ly-9, legTop.Min.X+19, ly), 2, orderCategoryColors[cIdx], nil)
		drawFaceText(img, f.bold11, fmt.Sprintf("%s (%s)", boostOrderCategoryLabels[cIdx], formatSharePct(ds.TotalOrderCounts[cIdx], ds.TotalRuns)), legTop.Min.X+24, ly, graphTextBright)
	}

	// Bottom Card: Token Rule Share + Banker % Trend Line
	botCard := image.Rect(outerPad, topCard.Max.Y+14, outerPad+cardW, imgH-outerPad)
	drawRoundedBox(img, botCard, 12, graphCardBg, graphCardBorder)

	bTitle := "Token Rules & Banker Adoption by Month"
	drawFaceText(img, f.bold15, bTitle, botCard.Min.X+18, botCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "100% stacked token rules · Gold line & dots = % Banker-style runs",
		botCard.Min.X+18+measureFaceText(f.bold15, bTitle)+14, botCard.Min.Y+28, graphTextMuted)

	bTop := botCard.Min.Y + 52
	bBottom := botCard.Max.Y - 32
	bH := bBottom - bTop

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := bBottom - int(math.Round(frac*float64(bH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f%%", frac*100), plotLeft-8, ly+4, graphTextMuted)
	}

	if len(ds.Months) == 0 || ds.TotalRuns == 0 {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, bTop, bBottom, "No token rule history recorded yet")
	} else {
		slotW, barW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		var prevBX, prevBY int
		hasPrevB := false
		type bPt struct {
			x, y int
			pct  float64
			ok   bool
		}
		bPts := make([]bPt, len(ds.Months))

		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			bx := cx - barW/2
			if m.TotalRuns > 0 {
				curBottom := bBottom
				for tIdx := range int(tokenCategoryCount) {
					cnt := m.TokenRuleCounts[tIdx]
					if cnt <= 0 {
						continue
					}
					segH := max(2, int(math.Round((float64(cnt)/float64(m.TotalRuns))*float64(bH))))
					topY := max(bTop, curBottom-segH)
					draw.Draw(img, image.Rect(bx, topY, bx+barW, curBottom), &image.Uniform{tokenCategoryColors[tIdx]}, image.Point{}, draw.Src)
					curBottom = topY
				}
				bPct := float64(m.BankerRuns) / float64(m.TotalRuns)
				by := bBottom - int(math.Round(bPct*float64(bH)))
				bPts[i] = bPt{x: cx, y: by, pct: bPct * 100.0, ok: true}
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, bBottom+16, graphTextSecondary)
		}

		for i := range bPts {
			if bPts[i].ok {
				if hasPrevB {
					drawThickSegment(img, prevBX, prevBY, bPts[i].x, bPts[i].y, 1, graphDropGold)
				}
				prevBX, prevBY, hasPrevB = bPts[i].x, bPts[i].y, true
			}
		}
		for i := range bPts {
			if bPts[i].ok {
				drawFilledCircle(img, bPts[i].x, bPts[i].y, 5, graphTextDarkInk)
				drawFilledCircle(img, bPts[i].x, bPts[i].y, 3, graphDropGold)
				drawFaceCentered(img, f.bold11, fmt.Sprintf("B:%.0f%%", bPts[i].pct), bPts[i].x, bTop-5, graphDropGold)
			}
		}
	}

	legBot := image.Rect(plotRight+14, botCard.Min.Y+42, botCard.Max.X-16, botCard.Max.Y-16)
	drawRoundedBox(img, legBot, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "TOKEN RULES", legBot.Min.X+10, legBot.Min.Y+18, graphTextSecondary)
	for tIdx := range int(tokenCategoryCount) {
		ly := legBot.Min.Y + 37 + tIdx*30
		drawRoundedBox(img, image.Rect(legBot.Min.X+10, ly-9, legBot.Min.X+19, ly), 2, tokenCategoryColors[tIdx], nil)
		drawFaceText(img, f.bold11, fmt.Sprintf("%s (%s)", tokenRuleCategoryLabels[tIdx], formatSharePct(ds.TotalTokenCounts[tIdx], ds.TotalRuns)), legBot.Min.X+24, ly, graphTextBright)
	}

	return encodePNG(img)
}

// 4. RenderMonthlyParticipationGraph renders Unique Farmers/Coordinators & Seat Roles / Co-op Fill %.
func RenderMonthlyParticipationGraph(ds *MonthlyAnalyticsDataset) ([]byte, error) {
	f := loadGraphFonts()
	accent := roleMainColor

	const (
		imgW     = 1160
		imgH     = 768
		outerPad = 22
		cardW    = imgW - outerPad*2
	)
	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(img, img.Bounds(), &image.Uniform{graphBgColor}, image.Point{}, draw.Src)

	avgFillStr := "—"
	if ds.OverallFillCount > 0 {
		avgFillStr = fmt.Sprintf("%.0f%%", (ds.OverallFillSum/float64(ds.OverallFillCount))*100.0)
	}
	totalSeats := ds.TotalMainSeats + ds.TotalAltSeats + ds.TotalHelperSeats
	altHelpStr := formatSharePct(ds.TotalAltSeats+ds.TotalHelperSeats, totalSeats)

	title := "Monthly Participation & Co-op Health"
	if ds.ServerScoped {
		title = "Server Participation & Co-op Health"
	}
	headerRect := image.Rect(outerPad, outerPad, outerPad+cardW, outerPad+92)
	drawMonthlyHeaderCard(img, f, headerRect, accent, title, ds.ServerScoped, ds.ScopeLabel,
		monthlySpanSubtitle(ds, "Unique participants, roles & co-op fill rates"),
		[]headerKPI{
			{"PEAK FARMERS", fmt.Sprintf("%d", ds.PeakMonthlyFarmers), roleMainColor},
			{"PEAK COORDS", fmt.Sprintf("%d", ds.PeakMonthlyCoords), coordGoldColor},
			{"AVG COOP FILL", avgFillStr, roleHelperColor},
			{"ALT + HELPER", altHelpStr, roleAltColor},
		},
	)

	plotLeft := outerPad + 64
	plotRight := outerPad + cardW - 166

	// Top Card: Unique Active Farmers & Unique Coordinators per Month
	topCard := image.Rect(outerPad, headerRect.Max.Y+14, outerPad+cardW, headerRect.Max.Y+14+346)
	drawRoundedBox(img, topCard, 12, graphCardBg, graphCardBorder)

	tTitle := "Unique Active Farmers & Coordinators per Month"
	drawFaceText(img, f.bold15, tTitle, topCard.Min.X+18, topCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Distinct participants active in at least one started contract during the month",
		topCard.Min.X+18+measureFaceText(f.bold15, tTitle)+14, topCard.Min.Y+28, graphTextMuted)

	tTop := topCard.Min.Y + 56
	tBottom := topCard.Max.Y - 34
	tH := tBottom - tTop

	maxUsers := max(ds.PeakMonthlyFarmers, ds.PeakMonthlyCoords)
	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := tBottom - int(math.Round(frac*float64(tH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxUsers > 0 && frac > 0 {
			drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f", float64(maxUsers)*frac), plotLeft-8, ly+4, graphTextMuted)
		}
	}

	if len(ds.Months) == 0 || maxUsers == 0 {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, tTop, tBottom, "No participant activity recorded yet")
	} else {
		slotW, groupW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		subW := max(8, (groupW-4)/2)
		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			fx := cx - subW - 1
			kx := cx + 1
			if m.UniqueFarmers > 0 {
				fh := max(3, int(math.Round((float64(m.UniqueFarmers)/float64(maxUsers))*float64(tH))))
				drawRoundedBox(img, image.Rect(fx, tBottom-fh, fx+subW, tBottom), 4, roleMainColor, nil)
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%d", m.UniqueFarmers), fx+subW/2, tBottom-fh-4, roleMainColor)
			}
			if m.UniqueCoordinators > 0 {
				kh := max(3, int(math.Round((float64(m.UniqueCoordinators)/float64(maxUsers))*float64(tH))))
				drawRoundedBox(img, image.Rect(kx, tBottom-kh, kx+subW, tBottom), 4, coordGoldColor, nil)
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%d", m.UniqueCoordinators), kx+subW/2, tBottom-kh-4, coordGoldColor)
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, tBottom+16, graphTextSecondary)
		}
	}

	legTop := image.Rect(plotRight+14, topCard.Min.Y+46, topCard.Max.X-16, topCard.Max.Y-18)
	drawRoundedBox(img, legTop, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "PARTICIPANTS", legTop.Min.X+10, legTop.Min.Y+20, graphTextSecondary)

	drawRoundedBox(img, image.Rect(legTop.Min.X+10, legTop.Min.Y+42, legTop.Min.X+20, legTop.Min.Y+52), 2, roleMainColor, nil)
	drawFaceText(img, f.bold11, "Unique Farmers", legTop.Min.X+26, legTop.Min.Y+51, graphTextBright)
	drawFaceText(img, f.reg10, fmt.Sprintf("Peak %d / mo", ds.PeakMonthlyFarmers), legTop.Min.X+26, legTop.Min.Y+66, graphTextMuted)

	drawRoundedBox(img, image.Rect(legTop.Min.X+10, legTop.Min.Y+100, legTop.Min.X+20, legTop.Min.Y+110), 2, coordGoldColor, nil)
	drawFaceText(img, f.bold11, "Coordinators", legTop.Min.X+26, legTop.Min.Y+109, graphTextBright)
	drawFaceText(img, f.reg10, fmt.Sprintf("Peak %d / mo", ds.PeakMonthlyCoords), legTop.Min.X+26, legTop.Min.Y+124, graphTextMuted)

	// Bottom Card: Total Seats Filled (Main / Alt / Helper) & Avg Co-op Fill %
	botCard := image.Rect(outerPad, topCard.Max.Y+14, outerPad+cardW, imgH-outerPad)
	drawRoundedBox(img, botCard, 12, graphCardBg, graphCardBorder)

	bTitle := "Co-op Seats Filled by Role & Average Fill Rate"
	drawFaceText(img, f.bold15, bTitle, botCard.Min.X+18, botCard.Min.Y+28, graphTextBright)
	drawFaceText(img, f.reg11, "Stacked farmer seats (Main / Alt / Helper) · % above bar = average co-op fill ratio",
		botCard.Min.X+18+measureFaceText(f.bold15, bTitle)+14, botCard.Min.Y+28, graphTextMuted)

	bTop := botCard.Min.Y + 54
	bBottom := botCard.Max.Y - 32
	bH := bBottom - bTop

	maxSeats := 0
	for _, m := range ds.Months {
		s := m.MainSeats + m.AltSeats + m.HelperSeats
		if s > maxSeats {
			maxSeats = s
		}
	}

	for _, frac := range []float64{0.0, 0.5, 1.0} {
		ly := bBottom - int(math.Round(frac*float64(bH)))
		for x := plotLeft; x < plotRight; x++ {
			img.Set(x, ly, graphGridLineColor)
		}
		if maxSeats > 0 && frac > 0 {
			drawFaceRight(img, f.reg10, fmt.Sprintf("%.0f", float64(maxSeats)*frac), plotLeft-8, ly+4, graphTextMuted)
		}
	}

	if len(ds.Months) == 0 || maxSeats == 0 {
		drawEmptyPlotNotice(img, f, plotLeft, plotRight, bTop, bBottom, "No seat participation recorded yet")
	} else {
		slotW, barW := monthSlotGeometry(plotLeft, plotRight, len(ds.Months))
		roleCols := [3]color.RGBA{roleMainColor, roleAltColor, roleHelperColor}
		for i, m := range ds.Months {
			cx := plotLeft + i*slotW + slotW/2
			bx := cx - barW/2
			counts := [3]int{m.MainSeats, m.AltSeats, m.HelperSeats}
			curBottom := bBottom
			for rIdx := range 3 {
				if counts[rIdx] <= 0 {
					continue
				}
				segH := max(2, int(math.Round((float64(counts[rIdx])/float64(maxSeats))*float64(bH))))
				topY := max(bTop, curBottom-segH)
				draw.Draw(img, image.Rect(bx, topY, bx+barW, curBottom), &image.Uniform{roleCols[rIdx]}, image.Point{}, draw.Src)
				curBottom = topY
			}
			if m.FillRatioCount > 0 {
				fillPct := (m.FillRatioSum / float64(m.FillRatioCount)) * 100.0
				drawFaceCentered(img, f.bold11, fmt.Sprintf("%.0f%%", fillPct), cx, curBottom-5, roleHelperColor)
			}
			drawFaceCentered(img, f.reg10, formatMonthAxisTick(m, len(ds.Months)), cx, bBottom+16, graphTextSecondary)
		}
	}

	legBot := image.Rect(plotRight+14, botCard.Min.Y+44, botCard.Max.X-16, botCard.Max.Y-16)
	drawRoundedBox(img, legBot, 8, graphSubCardBg, graphCardBorder)
	drawFaceText(img, f.bold11, "SEAT ROLES", legBot.Min.X+10, legBot.Min.Y+20, graphTextSecondary)

	roleSpecs := []struct {
		name string
		cnt  int
		col  color.RGBA
	}{
		{"Main", ds.TotalMainSeats, roleMainColor},
		{"Alt", ds.TotalAltSeats, roleAltColor},
		{"Helper", ds.TotalHelperSeats, roleHelperColor},
	}
	for idx, rs := range roleSpecs {
		ly := legBot.Min.Y + 46 + idx*44
		drawRoundedBox(img, image.Rect(legBot.Min.X+10, ly-9, legBot.Min.X+20, ly+1), 2, rs.col, nil)
		drawFaceText(img, f.bold11, fmt.Sprintf("%s (%s)", rs.name, formatSharePct(rs.cnt, totalSeats)), legBot.Min.X+25, ly, graphTextBright)
		drawFaceText(img, f.reg10, fmt.Sprintf("%d seats", rs.cnt), legBot.Min.X+25, ly+15, graphTextMuted)
	}

	return encodePNG(img)
}

func encodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
