package boost

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	xdraw "golang.org/x/image/draw"
)

var (
	cachedEventIcons        = make(map[string]image.Image)
	cachedEventIconsLock    sync.RWMutex
	cachedEventIconPNGs     = make(map[string][]byte)
	cachedEventIconPNGsLock sync.RWMutex

	eventPinkColor        = color.RGBA{R: 0xEE, G: 0x0C, B: 0x7A, A: 255}
	eventUltraStartColor  = color.RGBA{R: 0xF7, G: 0x94, B: 0x1D, A: 255}
	eventUltraEndColor    = color.RGBA{R: 0x8E, G: 0x3C, B: 0xE8, A: 255}
	eventPillBgColor      = color.RGBA{R: 0x1F, G: 0x20, B: 0x24, A: 255}
	eventPillBorderColor  = color.RGBA{R: 0x3A, G: 0x3C, B: 0x42, A: 255}
	eventUltraBadgeBg     = color.RGBA{R: 0x36, G: 0x23, B: 0x48, A: 255}
	eventUltraBadgeBorder = color.RGBA{R: 0x9B, G: 0x59, B: 0xB6, A: 255}
	eventUltraBadgeText   = color.RGBA{R: 0xD8, G: 0xB4, B: 0xFE, A: 255}
)

func eventIconFileName(eventType string) string {
	switch eventType {
	case "boost-duration":
		return "icon_boost_duration.png"
	case "boost-sale":
		return "icon_lightning.png"
	case "crafting-sale":
		return "icon_afx_craft.png"
	case "drone-boost":
		return "icon_drone_boost.png"
	case "earnings-boost":
		return "icon_earnings_boost.png"
	case "epic-research-sale":
		return "icon_research_sale.png"
	case "gift-boost":
		return "icon_gift_boost.png"
	case "hab-sale":
		return "icon_hab_sale.png"
	case "mission-capacity":
		return "icon_afx_chest_2.png"
	case "mission-duration":
		return "icon_afx_mission_duration.png"
	case "mission-fuel":
		return "icon_afx_mission_fuel.png"
	case "piggy-boost":
		return "icon_piggy_multiply.png"
	case "piggy-cap-boost":
		return "icon_piggy_golden_egg.png"
	case "piggy-level-up":
		return "icon_piggy_level_up.png"
	case "prestige-boost":
		return "icon_prestige_boost.png"
	case "research-sale":
		return "icon_research_sale.png"
	case "shell-sale":
		return "icon_shells_v2.png"
	case "vehicle-sale":
		return "icon_vehicle_sale.png"
	default:
		return "icon_gift_boost.png"
	}
}

func findEventIconFile(eventType string) string {
	fileName := eventIconFileName(eventType)
	dirCandidates := []string{}
	if config.BannerPath != "" {
		dirCandidates = append(dirCandidates, config.BannerPath)
	}
	dirCandidates = append(dirCandidates,
		"banners",
		"./banners",
		"../banners",
		"../../banners",
		"emoji",
		"./emoji",
		"../emoji",
		"../../emoji",
	)
	for _, dir := range dirCandidates {
		p := filepath.Join(dir, fileName)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}

	// If not found in any candidate directory, try downloading to config.BannerPath
	targetDir := config.BannerPath
	if targetDir == "" {
		targetDir = "banners"
	}
	_ = bottools.DownloadLatestEggImages(targetDir)

	p := filepath.Join(targetDir, fileName)
	if _, err := os.Stat(p); err == nil {
		return p
	}

	// If the directory scan was skipped due to its cooldown sentinel, fetch the
	// specific missing icon directly from GitHub.
	if err := downloadEventIconFromGitHub(fileName, p); err == nil {
		return p
	}
	return ""
}

const eventIconGitHubBaseURL = "https://raw.githubusercontent.com/mkmccarty/TokenTimeBoostBot/main/emoji/"

func downloadEventIconFromGitHub(fileName, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(eventIconGitHubBaseURL + fileName)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d downloading %s", resp.StatusCode, fileName)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, data, 0644)
}

// loadAndScaleEventIcon loads the event icon PNG, scales it, and tints opaque pixels white
// so every icon renders as a crisp white silhouette inside the game pill.
func loadAndScaleEventIcon(eventType string, size int) image.Image {
	key := fmt.Sprintf("%s_%d", eventType, size)
	cachedEventIconsLock.RLock()
	if img, ok := cachedEventIcons[key]; ok {
		cachedEventIconsLock.RUnlock()
		return img
	}
	cachedEventIconsLock.RUnlock()

	filePath := findEventIconFile(eventType)
	if filePath == "" {
		return nil
	}

	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	src, err := png.Decode(f)
	if err != nil {
		return nil
	}

	scaled := image.NewRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, src.Bounds(), draw.Over, nil)

	// Tint to crisp white using valid premultiplied alpha (R=G=B=A), except for
	// icons that should retain their original colors (e.g. mission-capacity chest).
	if !keepOriginalEventIconColor(eventType) {
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				_, _, _, a := scaled.At(x, y).RGBA()
				alpha := uint8(a >> 8)
				scaled.SetRGBA(x, y, color.RGBA{R: alpha, G: alpha, B: alpha, A: alpha})
			}
		}
	}

	cachedEventIconsLock.Lock()
	cachedEventIcons[key] = scaled
	cachedEventIconsLock.Unlock()

	return scaled
}

func keepOriginalEventIconColor(eventType string) bool {
	return eventType == "mission-capacity"
}

// drawGradientCapsule draws a horizontal-gradient pill (or solid color when start == end).
func drawGradientCapsule(img *image.RGBA, r image.Rectangle, startCol, endCol color.RGBA) {
	drawGradientRoundedRect(img, r, r.Dy()/2, startCol, endCol, false)
}

// drawGradientRoundedRect draws a rounded rectangle filled with a solid or gradient color.
func drawGradientRoundedRect(img *image.RGBA, r image.Rectangle, radius int, startCol, endCol color.RGBA, diagonal bool) {
	w := r.Dx()
	h := r.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if radius > w/2 {
		radius = w / 2
	}
	if radius > h/2 {
		radius = h / 2
	}
	rSq := radius * radius

	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dx := 0
			if x < r.Min.X+radius {
				dx = (r.Min.X + radius) - x
			} else if x >= r.Max.X-radius {
				dx = x - (r.Max.X - radius - 1)
			}

			dy := 0
			if y < r.Min.Y+radius {
				dy = (r.Min.Y + radius) - y
			} else if y >= r.Max.Y-radius {
				dy = y - (r.Max.Y - radius - 1)
			}

			if dx > 0 && dy > 0 && dx*dx+dy*dy > rSq {
				continue
			}

			var t float64
			if diagonal {
				t = (float64(x-r.Min.X) + 0.5*float64(y-r.Min.Y)) / (float64(max(1, w-1)) + 0.5*float64(max(1, h-1)))
			} else {
				t = float64(x-r.Min.X) / float64(max(1, w-1))
			}
			c := color.RGBA{
				R: uint8(float64(startCol.R) + t*(float64(endCol.R)-float64(startCol.R))),
				G: uint8(float64(startCol.G) + t*(float64(endCol.G)-float64(startCol.G))),
				B: uint8(float64(startCol.B) + t*(float64(endCol.B)-float64(startCol.B))),
				A: 255,
			}
			img.SetRGBA(x, y, c)
		}
	}
}

// EventIconAttachmentName returns a stable attachment filename for an event's normal or ultra badge icon.
func EventIconAttachmentName(eventType string, ultra bool) string {
	base := strings.TrimSuffix(eventIconFileName(eventType), ".png")
	variant := "normal"
	if ultra {
		variant = "ultra"
	}
	return fmt.Sprintf("event_%s_%s.png", base, variant)
}

// RenderEventIconImage renders a 128x128 square Discord thumbnail icon for an event:
// pink badge for normal events, orange-to-purple gradient badge for Ultra events,
// with the event's white silhouette icon centered inside.
func RenderEventIconImage(eventType string, ultra bool) ([]byte, error) {
	cacheKey := EventIconAttachmentName(eventType, ultra)
	cachedEventIconPNGsLock.RLock()
	if data, ok := cachedEventIconPNGs[cacheKey]; ok {
		cachedEventIconPNGsLock.RUnlock()
		return data, nil
	}
	cachedEventIconPNGsLock.RUnlock()

	const (
		size     = 128
		radius   = 28
		iconSize = 78
	)

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	if ultra {
		drawGradientRoundedRect(img, img.Bounds(), radius, eventUltraStartColor, eventUltraEndColor, true)
	} else {
		drawGradientRoundedRect(img, img.Bounds(), radius, eventPinkColor, eventPinkColor, false)
	}

	icon := loadAndScaleEventIcon(eventType, iconSize)
	if icon != nil {
		offset := (size - iconSize) / 2
		draw.Draw(img, image.Rect(offset, offset, offset+iconSize, offset+iconSize), icon, image.Point{}, draw.Over)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	out := buf.Bytes()

	if icon != nil {
		cachedEventIconPNGsLock.Lock()
		cachedEventIconPNGs[cacheKey] = out
		cachedEventIconPNGsLock.Unlock()
	}

	return out, nil
}

// FormatEventGameBadgeText returns the short game-style multiplier/discount label for an event.
func FormatEventGameBadgeText(ev ei.EggEvent) string {
	switch ev.EventType {
	case "research-sale", "hab-sale", "vehicle-sale", "epic-research-sale", "boost-sale", "crafting-sale", "shell-sale":
		if ev.Multiplier > 0 && ev.Multiplier < 1.0 {
			pct := math.Round((1.0 - ev.Multiplier) * 100.0)
			return fmt.Sprintf("%.0f%% OFF", pct)
		}
	case "mission-duration":
		if ev.Multiplier > 0 && ev.Multiplier < 1.0 {
			pct := math.Round((1.0 - ev.Multiplier) * 100.0)
			return fmt.Sprintf("-%.0f%%", pct)
		}
	case "piggy-cap-boost":
		return "NO CAP"
	case "piggy-level-up":
		return fmt.Sprintf("+%g", ev.Multiplier)
	}

	if strings.HasPrefix(strings.TrimSpace(ev.Message), "+") {
		return fmt.Sprintf("+%g", ev.Multiplier)
	}
	return fmt.Sprintf("%gx", ev.Multiplier)
}

func eventDisplayName(eventType string) string {
	switch eventType {
	case "boost-duration":
		return "Boost Duration"
	case "boost-sale":
		return "Boost Sale"
	case "crafting-sale":
		return "Crafting Sale"
	case "drone-boost":
		return "Drone Boost"
	case "earnings-boost":
		return "Earnings Boost"
	case "epic-research-sale":
		return "Epic Research Sale"
	case "gift-boost":
		return "Generous Gifts"
	case "hab-sale":
		return "Hab Sale"
	case "mission-capacity":
		return "Mission Capacity"
	case "mission-duration":
		return "Mission Duration"
	case "mission-fuel":
		return "Mission Fuel"
	case "piggy-boost":
		return "Piggy Boost"
	case "piggy-cap-boost":
		return "Uncapped Piggy"
	case "piggy-level-up":
		return "Piggy Level Up"
	case "prestige-boost":
		return "Prestige Boost"
	case "research-sale":
		return "Research Sale"
	case "shell-sale":
		return "Shell Sale"
	case "vehicle-sale":
		return "Vehicle Sale"
	default:
		return eventType
	}
}

// RenderEventsImage renders a game-styled card listing all active/today events with
// their pink/Ultra rounded icon pills, game multiplier text, and start/end times.
func RenderEventsImage(events []ei.EggEvent, now time.Time) ([]byte, error) {
	if len(events) == 0 {
		return nil, fmt.Errorf("no events to render")
	}

	headerTitleFonts := newColleggtibleFontSet(32.0, 28.0)
	headerSubFonts := newColleggtibleFontSet(22.0, 19.0)
	pillValueFonts := newColleggtibleFontSet(30.0, 26.0)
	eventTitleFonts := newColleggtibleFontSet(27.0, 23.0)
	eventDescFonts := newColleggtibleFontSet(22.0, 19.0)
	badgeFonts := newColleggtibleFontSet(18.0, 16.0)

	const (
		canvasW       = 620
		padX          = 20
		padY          = 20
		headerH       = 74
		headerGap     = 12
		cardPad       = 14
		rowH          = 84
		rowGap        = 6
		outerPillW    = 244
		outerPillH    = 60
		innerCapW     = 88
		innerCapH     = 42
		iconSz        = 30
		pillToTextGap = 20
	)

	cardH := cardPad*2 + len(events)*rowH + max(0, len(events)-1)*rowGap
	canvasH := padY*2 + headerH + headerGap + cardH

	img := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	draw.Draw(img, img.Bounds(), &image.Uniform{colImgBg}, image.Point{}, draw.Src)

	// ==================== Header Card ====================
	headerRect := image.Rect(padX, padY, canvasW-padX, padY+headerH)
	drawRoundedBox(img, headerRect, 12, colImgHeaderBg, colImgHeaderBorder)

	drawRuneStringBoldAt(img, headerTitleFonts.lf, headerTitleFonts.fallbackFace, "EGG, INC. EVENTS", padX+20, padY+38, colImgGold)

	dateStr := now.UTC().Format("Mon, Jan 2, 2006")
	dateW := measureRuneString(headerSubFonts.lf, headerSubFonts.fallbackFace, dateStr)
	drawRuneStringAt(img, headerSubFonts.lf, headerSubFonts.fallbackFace, dateStr, canvasW-padX-20-dateW, padY+36, colImgHeaderSilver)

	subStr := fmt.Sprintf("%d active event(s)", len(events))
	drawRuneStringAt(img, headerSubFonts.lf, headerSubFonts.fallbackFace, subStr, padX+20, padY+60, colImgMuted)

	// ==================== Events Card ====================
	cardTopY := padY + headerH + headerGap
	cardRect := image.Rect(padX, cardTopY, canvasW-padX, cardTopY+cardH)
	drawRoundedBox(img, cardRect, 12, colImgCardBg, colImgCardBorder)

	rowStartX := padX + cardPad
	rowRightX := canvasW - padX - cardPad

	for i, ev := range events {
		rowY := cardTopY + cardPad + i*(rowH+rowGap)

		// Outer dark game pill
		pillY := rowY + (rowH-outerPillH)/2
		pillRect := image.Rect(rowStartX, pillY, rowStartX+outerPillW, pillY+outerPillH)
		drawRoundedBox(img, pillRect, outerPillH/2, eventPillBgColor, eventPillBorderColor)

		// Inner capsule (pink for Common, orange->purple gradient for Ultra)
		capX := pillRect.Min.X + 10
		capY := pillRect.Min.Y + (outerPillH-innerCapH)/2
		capRect := image.Rect(capX, capY, capX+innerCapW, capY+innerCapH)
		if ev.Ultra {
			drawGradientCapsule(img, capRect, eventUltraStartColor, eventUltraEndColor)
		} else {
			drawGradientCapsule(img, capRect, eventPinkColor, eventPinkColor)
		}

		// Centered white event icon inside capsule
		if icon := loadAndScaleEventIcon(ev.EventType, iconSz); icon != nil {
			ix := capX + (innerCapW-iconSz)/2
			iy := capY + (innerCapH-iconSz)/2
			draw.Draw(img, image.Rect(ix, iy, ix+iconSz, iy+iconSz), icon, image.Point{}, draw.Over)
		}

		// Game value text inside the right side of the dark pill (e.g. 2x, +4, 35% OFF)
		valStr := FormatEventGameBadgeText(ev)
		valAreaX := capRect.Max.X + 8
		valAreaW := pillRect.Max.X - 14 - valAreaX
		valW := measureRuneString(pillValueFonts.lf, pillValueFonts.fallbackFace, valStr)
		valX := valAreaX + max(0, (valAreaW-valW)/2)
		drawRuneStringAt(img, pillValueFonts.lf, pillValueFonts.fallbackFace, valStr, valX, pillY+40, colImgWhite)

		// Event details to the right of the pill
		detailX := pillRect.Max.X + pillToTextGap
		titleStr := eventDisplayName(ev.EventType)
		drawRuneStringBoldAt(img, eventTitleFonts.lf, eventTitleFonts.fallbackFace, titleStr, detailX, rowY+24, colImgWhite)

		if ev.Ultra {
			titleW := measureRuneString(eventTitleFonts.lf, eventTitleFonts.fallbackFace, titleStr)
			uText := "ULTRA"
			uW := measureRuneString(badgeFonts.lf, badgeFonts.fallbackFace, uText) + 14
			uX := detailX + titleW + 10
			if uX+uW <= rowRightX {
				drawRoundedBox(img, image.Rect(uX, rowY+4, uX+uW, rowY+26), 6, eventUltraBadgeBg, eventUltraBadgeBorder)
				drawRuneStringAt(img, badgeFonts.lf, badgeFonts.fallbackFace, uText, uX+7, rowY+21, eventUltraBadgeText)
			}
		}

		// Start & End time on separate lines (UTC)
		startStr := fmt.Sprintf("Starts %s", ev.StartTime.UTC().Format("Jan 2 15:04 UTC"))
		endStr := fmt.Sprintf("Ends %s", ev.EndTime.UTC().Format("Jan 2 15:04 UTC"))
		drawRuneStringAt(img, eventDescFonts.lf, eventDescFonts.fallbackFace, startStr, detailX, rowY+50, colImgHeaderSilver)
		drawRuneStringAt(img, eventDescFonts.lf, eventDescFonts.fallbackFace, endStr, detailX, rowY+74, colImgMuted)

		// Hairline divider between rows
		if i < len(events)-1 {
			divY := rowY + rowH + rowGap/2
			drawHLine(img, rowStartX, rowRightX, divY, 1, colImgDivider)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
