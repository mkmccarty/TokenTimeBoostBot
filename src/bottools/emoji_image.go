package bottools

import (
	"bytes"
	"image"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

const (
	defaultTwemojiBaseURL  = "https://cdn.jsdelivr.net/gh/jdecked/twemoji@latest/assets/72x72/"
	defaultEmojiCacheDir   = "ttbb-data/emoji-cache"
	emojiFetchTimeout      = 3 * time.Second
	emojiMaxResponseBytes  = 256 * 1024
	emojiMissRetryDuration = time.Hour

	defaultCJKFontURL      = "https://raw.githubusercontent.com/notofonts/noto-cjk/main/Sans/OTF/Korean/NotoSansCJKkr-Regular.otf"
	defaultCJKFontFilename = "NotoSansCJKkr-Regular.otf"
	defaultCJKFontCacheDir = "ttbb-data/fonts"
	cjkFontFetchTimeout    = 20 * time.Second
	cjkFontMaxBytes        = 32 * 1024 * 1024
)

type emojiCacheEntry struct {
	img        image.Image
	missing    bool
	retryAfter time.Time
}

var (
	emojiCacheMu    sync.RWMutex
	emojiMemCache   = make(map[string]emojiCacheEntry)
	localEmojiCache = make(map[string]emojiCacheEntry)
	emojiBaseURL    = defaultTwemojiBaseURL
	emojiCacheDir   = defaultEmojiCacheDir
	emojiHTTPCli    = &http.Client{Timeout: emojiFetchTimeout}

	goregularSFNTOnce sync.Once
	goregularSFNT     *sfnt.Font

	cjkFallbackOnce sync.Once
	cjkFallbackSFNT *sfnt.Font
	cjkFontURL      = defaultCJKFontURL
	cjkFontCacheDir = defaultCJKFontCacheDir
)

// EmojiMetrics returns the square icon size and horizontal advance for inline emojis matching face.
func EmojiMetrics(face font.Face) (size, advance int) {
	ascent := face.Metrics().Ascent.Ceil()
	size = max(12, ascent)
	return size, size + 2
}

// GetGoRegularSFNT parses and caches goregular.TTF once.
func GetGoRegularSFNT() *sfnt.Font {
	goregularSFNTOnce.Do(func() {
		if f, err := opentype.Parse(goregular.TTF); err == nil {
			goregularSFNT = f
		}
	})
	return goregularSFNT
}

// GetCJKFallbackSFNT probes cached/banner, Linux, and macOS font paths and caches the first CJK/Hangul font found.
// If no local font is found, it downloads NotoSansCJKkr-Regular.otf once into ttbb-data/fonts/.
func GetCJKFallbackSFNT() *sfnt.Font {
	cjkFallbackOnce.Do(func() {
		candidates := []string{
			filepath.Join(cjkFontCacheDir, defaultCJKFontFilename),
			filepath.Join(config.BannerPath, "NotoSansKR-Regular.ttf"),
			filepath.Join(config.BannerPath, "NotoSansKR-Regular.otf"),
			filepath.Join(config.BannerPath, defaultCJKFontFilename),
			filepath.Join(config.BannerPath, "NotoSansCJK-Regular.ttc"),
			"./banners/NotoSansKR-Regular.ttf",
			"./banners/NotoSansKR-Regular.otf",
			"./banners/" + defaultCJKFontFilename,
			"./banners/NotoSansCJK-Regular.ttc",
			"../banners/NotoSansKR-Regular.ttf",
			"../../banners/NotoSansKR-Regular.ttf",
			// Linux (Noto CJK / UnDotum)
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansKR-Regular.ttf",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/unfonts-core/UnDotum.ttf",
			// macOS
			"/System/Library/Fonts/Supplemental/AppleGothic.ttf",
			"/System/Library/Fonts/AppleSDGothicNeo.ttc",
			"/Library/Fonts/Arial Unicode.ttf",
		}
		for _, p := range candidates {
			if p == "" {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if sfFont := parseSFNTOrCollection(p, data); sfFont != nil {
				cjkFallbackSFNT = sfFont
				return
			}
		}

		if sfFont := downloadAndCacheCJKFont(cjkFontURL, cjkFontCacheDir); sfFont != nil {
			cjkFallbackSFNT = sfFont
		}
	})
	return cjkFallbackSFNT
}

func parseSFNTOrCollection(path string, data []byte) *sfnt.Font {
	if strings.HasSuffix(strings.ToLower(path), ".ttc") {
		coll, err := sfnt.ParseCollection(data)
		if err != nil || coll.NumFonts() == 0 {
			return nil
		}
		sfFont, err := coll.Font(0)
		if err != nil {
			return nil
		}
		return sfFont
	}
	sfFont, err := sfnt.Parse(data)
	if err != nil {
		return nil
	}
	return sfFont
}

func downloadAndCacheCJKFont(url, cacheDir string) *sfnt.Font {
	if url == "" || cacheDir == "" {
		return nil
	}
	cli := &http.Client{Timeout: cjkFontFetchTimeout}
	resp, err := cli.Get(url)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, cjkFontMaxBytes))
	if err != nil {
		return nil
	}
	sfFont, err := sfnt.Parse(data)
	if err != nil {
		return nil
	}
	if err := os.MkdirAll(cacheDir, 0o755); err == nil {
		dst := filepath.Join(cacheDir, defaultCJKFontFilename)
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, data, 0o644); err == nil {
			_ = os.Rename(tmp, dst)
		}
	}
	return sfFont
}

func hasSFNTGlyph(f *sfnt.Font, sfBuf *sfnt.Buffer, r rune) bool {
	if f == nil {
		return false
	}
	idx, err := f.GlyphIndex(sfBuf, r)
	return err == nil && idx != 0
}

// ChooseFallbackFace picks fallbackFace (goregular) when it has a glyph for r, otherwise lazily instantiates
// and uses the CJK/Hangul fallback font face if it supports r.
func ChooseFallbackFace(r rune, fallbackFace font.Face, cjkFace *font.Face, sfBuf *sfnt.Buffer) font.Face {
	if hasSFNTGlyph(GetGoRegularSFNT(), sfBuf, r) {
		return fallbackFace
	}
	cjkSFNT := GetCJKFallbackSFNT()
	if hasSFNTGlyph(cjkSFNT, sfBuf, r) {
		if *cjkFace == nil {
			fontSize := 20.0
			if fallbackFace != nil {
				if ascent := fallbackFace.Metrics().Ascent.Ceil(); ascent > 0 {
					fontSize = float64(ascent)
				}
			}
			face, err := opentype.NewFace(cjkSFNT, &opentype.FaceOptions{
				Size:    fontSize,
				DPI:     72,
				Hinting: font.HintingFull,
			})
			if err == nil {
				*cjkFace = face
			}
		}
		if *cjkFace != nil {
			return *cjkFace
		}
	}
	return fallbackFace
}

// LoadLocalEmojiIcon loads a PNG or GIF icon by name (without extension) from the local emoji/ or banner directory,
// falling back to disk cache and the bot's Discord CDN emoji URL (from ei.EmoteMap) when not present locally.
// Results (including misses) are cached in memory.
func LoadLocalEmojiIcon(name string) image.Image {
	if name == "" {
		return nil
	}
	emojiCacheMu.RLock()
	if entry, ok := localEmojiCache[name]; ok {
		emojiCacheMu.RUnlock()
		if entry.missing {
			if !entry.retryAfter.IsZero() && time.Now().After(entry.retryAfter) {
				// Retry after transient error backoff.
			} else {
				return nil
			}
		} else {
			return entry.img
		}
	} else {
		emojiCacheMu.RUnlock()
	}

	dirs := []string{"emoji", "./emoji", "../emoji", "../../emoji"}
	if config.BannerPath != "" {
		dirs = append([]string{config.BannerPath}, dirs...)
	}

	for _, dir := range dirs {
		for _, ext := range []string{".png", ".gif"} {
			p := filepath.Join(dir, name+ext)
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			var img image.Image
			if ext == ".gif" {
				img, err = gif.Decode(bytes.NewReader(data))
			} else {
				img, err = png.Decode(bytes.NewReader(data))
			}
			if err != nil {
				continue
			}
			emojiCacheMu.Lock()
			localEmojiCache[name] = emojiCacheEntry{img: img}
			emojiCacheMu.Unlock()
			return img
		}
	}

	// Check disk cache for previously fetched bot emojis.
	if img := loadEmojiFromDisk(name); img != nil {
		emojiCacheMu.Lock()
		localEmojiCache[name] = emojiCacheEntry{img: img}
		emojiCacheMu.Unlock()
		return img
	}

	// Fallback: fetch from Discord CDN using the bot's registered emoji ID.
	if rawURL := ei.GetBotEmojiURL(name, 128); rawURL != "" {
		pngURL := strings.Replace(rawURL, ".webp?", ".png?", 1)
		pngURL = strings.Replace(pngURL, ".gif?", ".png?", 1)
		img, status := fetchEmojiFromURL(pngURL)
		if img != nil {
			emojiCacheMu.Lock()
			localEmojiCache[name] = emojiCacheEntry{img: img}
			emojiCacheMu.Unlock()
			saveEmojiToDisk(name, img)
			return img
		}
		if status != http.StatusNotFound {
			emojiCacheMu.Lock()
			localEmojiCache[name] = emojiCacheEntry{
				missing:    true,
				retryAfter: time.Now().Add(emojiMissRetryDuration),
			}
			emojiCacheMu.Unlock()
			return nil
		}
	}

	emojiCacheMu.Lock()
	localEmojiCache[name] = emojiCacheEntry{missing: true}
	emojiCacheMu.Unlock()
	return nil
}

// isEmojiRune reports whether r falls in a Unicode block typically rendered as an emoji pictograph.
func isEmojiRune(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	case r >= 0x2300 && r <= 0x23FF:
		return true
	case r >= 0x2B00 && r <= 0x2BFF:
		return true
	case r == 0x203C || r == 0x2049 || r == 0x2122 || r == 0x2139:
		return true
	case r >= 0x2194 && r <= 0x21AA:
		return true
	case r == 0x24C2 || r == 0x25AA || r == 0x25AB || r == 0x25B6 || r == 0x25C0:
		return true
	case r >= 0x25FB && r <= 0x25FE:
		return true
	case r == 0x2934 || r == 0x2935 || r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299:
		return true
	default:
		return false
	}
}

// IsEmojiCluster reports whether a grapheme cluster is a candidate for Twemoji PNG rendering.
func IsEmojiCluster(cluster string) bool {
	if cluster == "" {
		return false
	}
	if len(cluster) == 1 && cluster[0] < utf8.RuneSelf {
		return false
	}
	for _, r := range cluster {
		if r == 0xFE0F || r == 0x200D || r == 0x20E3 || isEmojiRune(r) {
			return true
		}
	}
	return false
}

// EmojiClusterCandidates returns the ordered Twemoji hex filename stems to try for a grapheme cluster.
// Twemoji strips U+FE0F (variation selector-16) for non-ZWJ sequences; for ZWJ sequences we try both
// forms so either convention resolves cleanly.
func EmojiClusterCandidates(cluster string) []string {
	hasZWJ := false
	hasFE0F := false
	var withFE0F []string
	var withoutFE0F []string

	for _, r := range cluster {
		hex := strconv.FormatInt(int64(r), 16)
		withFE0F = append(withFE0F, hex)
		if r == 0x200D {
			hasZWJ = true
		}
		if r == 0xFE0F {
			hasFE0F = true
			continue
		}
		withoutFE0F = append(withoutFE0F, hex)
	}

	if len(withoutFE0F) == 0 {
		return nil
	}

	codeWith := strings.Join(withFE0F, "-")
	codeWithout := strings.Join(withoutFE0F, "-")

	if !hasFE0F {
		return []string{codeWith}
	}
	if hasZWJ {
		return []string{codeWith, codeWithout}
	}
	return []string{codeWithout, codeWith}
}

// LoadEmojiImage resolves a Twemoji PNG image for the given grapheme cluster using
// in-memory cache, on-disk cache, and finally an HTTP fetch. Returns nil if unavailable.
func LoadEmojiImage(cluster string) image.Image {
	if !IsEmojiCluster(cluster) {
		return nil
	}
	candidates := EmojiClusterCandidates(cluster)
	if len(candidates) == 0 {
		return nil
	}

	for _, code := range candidates {
		if img, decided := lookupEmojiMemCache(code); decided {
			if img != nil {
				return img
			}
			continue
		}

		if img := loadEmojiFromDisk(code); img != nil {
			storeEmojiMemCache(code, emojiCacheEntry{img: img})
			return img
		}

		img, status := fetchEmojiFromCDN(code)
		if img != nil {
			storeEmojiMemCache(code, emojiCacheEntry{img: img})
			saveEmojiToDisk(code, img)
			return img
		}

		if status == http.StatusNotFound {
			storeEmojiMemCache(code, emojiCacheEntry{missing: true})
		} else {
			storeEmojiMemCache(code, emojiCacheEntry{
				missing:    true,
				retryAfter: time.Now().Add(emojiMissRetryDuration),
			})
			return nil
		}
	}
	return nil
}

func lookupEmojiMemCache(code string) (image.Image, bool) {
	emojiCacheMu.RLock()
	entry, ok := emojiMemCache[code]
	emojiCacheMu.RUnlock()
	if !ok {
		return nil, false
	}
	if entry.missing {
		if !entry.retryAfter.IsZero() && time.Now().After(entry.retryAfter) {
			return nil, false
		}
		return nil, true
	}
	return entry.img, true
}

func storeEmojiMemCache(code string, entry emojiCacheEntry) {
	emojiCacheMu.Lock()
	emojiMemCache[code] = entry
	emojiCacheMu.Unlock()
}

func emojiDiskPath(code string) string {
	return filepath.Join(emojiCacheDir, code+".png")
}

func loadEmojiFromDisk(code string) image.Image {
	if emojiCacheDir == "" {
		return nil
	}
	data, err := os.ReadFile(emojiDiskPath(code))
	if err != nil {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

func saveEmojiToDisk(code string, img image.Image) {
	if emojiCacheDir == "" || img == nil {
		return
	}
	if err := os.MkdirAll(emojiCacheDir, 0o755); err != nil {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return
	}
	_ = os.WriteFile(emojiDiskPath(code), buf.Bytes(), 0o644)
}

func fetchEmojiFromCDN(code string) (image.Image, int) {
	if emojiBaseURL == "" {
		return nil, http.StatusNotFound
	}
	url := strings.TrimRight(emojiBaseURL, "/") + "/" + code + ".png"
	return fetchEmojiFromURL(url)
}

func fetchEmojiFromURL(url string) (image.Image, int) {
	resp, err := emojiHTTPCli.Get(url)
	if err != nil {
		return nil, 0
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, emojiMaxResponseBytes))
	if err != nil {
		return nil, 0
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, resp.StatusCode
	}
	return img, http.StatusOK
}
