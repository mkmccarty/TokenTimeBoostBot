package boost

import (
	"regexp"
	"testing"
)

func TestSaltEggscapeCoopID(t *testing.T) {
	base := "eggscape"
	prefixRe := regexp.MustCompile(`^[a-z0-9]{2}-eggscape$`)
	suffixRe := regexp.MustCompile(`^eggscape-[a-z0-9]{2}$`)
	bothRe := regexp.MustCompile(`^[a-z0-9]{2}-eggscape-[a-z0-9]{2}$`)

	var sawPrefix, sawSuffix, sawBoth bool
	for range 200 {
		got := saltEggscapeCoopID(base)
		switch {
		case prefixRe.MatchString(got):
			sawPrefix = true
		case suffixRe.MatchString(got):
			sawSuffix = true
		case bothRe.MatchString(got):
			sawBoth = true
		default:
			t.Fatalf("unexpected salted coop ID format: %q", got)
		}
	}

	if !sawPrefix || !sawSuffix || !sawBoth {
		t.Fatalf("expected all 3 salt variants (prefix=%v, suffix=%v, both=%v)", sawPrefix, sawSuffix, sawBoth)
	}
}
