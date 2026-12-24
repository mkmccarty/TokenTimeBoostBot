package boost

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
)

func makeSolidTestPNG(t *testing.T, c color.RGBA, size int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

func resetEmojiCacheForTest(t *testing.T, baseURL, cacheDir string) {
	t.Helper()
	prevURL := emojiBaseURL
	prevDir := emojiCacheDir
	prevCli := emojiHTTPCli

	emojiCacheMu.Lock()
	prevMem := emojiMemCache
	emojiMemCache = make(map[string]emojiCacheEntry)
	emojiCacheMu.Unlock()

	emojiBaseURL = baseURL
	emojiCacheDir = cacheDir
	emojiHTTPCli = &http.Client{}

	t.Cleanup(func() {
		emojiCacheMu.Lock()
		emojiMemCache = prevMem
		emojiCacheMu.Unlock()
		emojiBaseURL = prevURL
		emojiCacheDir = prevDir
		emojiHTTPCli = prevCli
	})
}

func TestIsEmojiCluster(t *testing.T) {
	tests := []struct {
		cluster string
		want    bool
	}{
		{"a", false},
		{"é", false},
		{"Δ", false},
		{"√", false},
		{"🚀", true},
		{"❤️", true},
		{"🇺🇸", true},
		{"1️⃣", true},
		{"👨‍💻", true},
	}
	for _, tc := range tests {
		if got := isEmojiCluster(tc.cluster); got != tc.want {
			t.Errorf("isEmojiCluster(%q) = %v, want %v", tc.cluster, got, tc.want)
		}
	}
}

func TestEmojiClusterCandidates(t *testing.T) {
	tests := []struct {
		cluster string
		want    []string
	}{
		{"🚀", []string{"1f680"}},
		{"❤️", []string{"2764", "2764-fe0f"}},
		{"🇺🇸", []string{"1f1fa-1f1f8"}},
		{"1️⃣", []string{"31-20e3", "31-fe0f-20e3"}},
		{"👨‍💻", []string{"1f468-200d-1f4bb"}},
	}
	for _, tc := range tests {
		got := emojiClusterCandidates(tc.cluster)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("emojiClusterCandidates(%q) = %v, want %v", tc.cluster, got, tc.want)
		}
	}
}

func TestLoadEmojiImageFetchesCachesAndRenders(t *testing.T) {
	rocketPNG := makeSolidTestPNG(t, color.RGBA{R: 0xff, G: 0x00, B: 0x00, A: 0xff}, 72)
	heartPNG := makeSolidTestPNG(t, color.RGBA{R: 0x00, G: 0xff, B: 0x00, A: 0xff}, 72)

	hits := make(map[string]int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		hits[name]++
		switch name {
		case "1f680.png":
			_, _ = w.Write(rocketPNG)
		case "2764.png":
			_, _ = w.Write(heartPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	resetEmojiCacheForTest(t, srv.URL, cacheDir)

	if img := loadEmojiImage("🚀"); img == nil {
		t.Fatal("expected rocket emoji image to load")
	}
	if img := loadEmojiImage("❤️"); img == nil {
		t.Fatal("expected heart emoji image to load via stripped fe0f")
	}
	// Second load must hit memory cache.
	if img := loadEmojiImage("🚀"); img == nil {
		t.Fatal("expected cached rocket emoji image")
	}
	if hits["1f680.png"] != 1 {
		t.Fatalf("expected 1 fetch for 1f680.png, got %d", hits["1f680.png"])
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "1f680.png")); err != nil {
		t.Fatalf("expected 1f680.png to be written to disk cache: %v", err)
	}

	// Missing emoji falls back cleanly without error.
	if img := loadEmojiImage("🛸"); img != nil {
		t.Fatal("expected nil for unserved emoji")
	}

	// Verify table rendering and alignment measurement.
	lf := loadContractReportFont(24.0)
	fallback := loadEmojiFallbackFont(21.0)
	_, emojiAdv := emojiMetrics(lf)
	oneEmojiW := measureRuneString(lf, fallback, "Alice 🚀")
	twoEmojiW := measureRuneString(lf, fallback, "Alice 🚀🚀")
	if twoEmojiW != oneEmojiW+emojiAdv {
		t.Fatalf("expected width %d (one %d + emojiAdv %d), got %d", oneEmojiW+emojiAdv, oneEmojiW, emojiAdv, twoEmojiW)
	}

	cols := []TableImageColumn{
		{Label: "Player", Align: bottools.StringAlignLeft},
		{Label: "Score", Align: bottools.StringAlignRight},
	}
	rows := []TableImageRow{
		{Cells: []TableImageCell{{Text: "Alice 🚀"}, {Text: "100"}}},
		{Cells: []TableImageCell{{Text: "Bob ❤️"}, {Text: "95"}}},
		{Cells: []TableImageCell{{Text: "Carol 🛸"}, {Text: "90"}}},
	}
	imgBytes, err := RenderTableImage(cols, rows)
	if err != nil {
		t.Fatalf("RenderTableImage failed: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		t.Fatalf("failed to decode rendered PNG: %v", err)
	}

	// Ensure at least one pure-red pixel from the rocket PNG was composited into the table image.
	foundRed := false
	b := decoded.Bounds()
	for y := b.Min.Y; y < b.Max.Y && !foundRed; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := decoded.At(x, y).RGBA()
			if r > 0xe000 && g < 0x2000 && bl < 0x2000 {
				foundRed = true
				break
			}
		}
	}
	if !foundRed {
		t.Fatal("expected rendered table image to contain composited rocket emoji pixels")
	}
}
