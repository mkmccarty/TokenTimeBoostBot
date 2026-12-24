package boost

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
)

const (
	defaultTwemojiBaseURL  = "https://cdn.jsdelivr.net/gh/jdecked/twemoji@latest/assets/72x72/"
	defaultEmojiCacheDir   = "ttbb-data/emoji-cache"
	emojiFetchTimeout      = 3 * time.Second
	emojiMaxResponseBytes  = 256 * 1024
	emojiMissRetryDuration = time.Hour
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
)

// loadLocalEmojiIcon loads a PNG or GIF icon by name (without extension) from the local emoji/ or banner directory.
// Results (including misses) are cached in memory.
func loadLocalEmojiIcon(name string) image.Image {
	if name == "" {
		return nil
	}
	emojiCacheMu.RLock()
	if entry, ok := localEmojiCache[name]; ok {
		emojiCacheMu.RUnlock()
		if entry.missing {
			return nil
		}
		return entry.img
	}
	emojiCacheMu.RUnlock()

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

// isEmojiCluster reports whether a grapheme cluster is a candidate for Twemoji PNG rendering.
func isEmojiCluster(cluster string) bool {
	if cluster == "" {
		return false
	}
	// Fast path: single ASCII rune is never an emoji.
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

// emojiClusterCandidates returns the ordered Twemoji hex filename stems to try for a grapheme cluster.
// Twemoji strips U+FE0F (variation selector-16) for non-ZWJ sequences; for ZWJ sequences we try both
// forms so either convention resolves cleanly.
func emojiClusterCandidates(cluster string) []string {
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

// loadEmojiImage resolves a Twemoji PNG image for the given grapheme cluster using
// in-memory cache, on-disk cache, and finally an HTTP fetch. Returns nil if unavailable.
func loadEmojiImage(cluster string) image.Image {
	if !isEmojiCluster(cluster) {
		return nil
	}
	candidates := emojiClusterCandidates(cluster)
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
			// Permanent miss for this candidate stem.
			storeEmojiMemCache(code, emojiCacheEntry{missing: true})
		} else {
			// Transient network error: back off before retrying.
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
