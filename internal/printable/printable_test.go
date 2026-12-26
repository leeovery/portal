package printable_test

import (
	"testing"

	"github.com/leeovery/portal/internal/printable"
	"github.com/leeovery/portal/internal/sourceguardtest"
)

const (
	bidiOverride = "\u202e"
	family       = "\U0001F468\u200d\U0001F469"
)

func TestText(t *testing.T) {
	tests := []struct {
		name, text, blanked string
		want                bool
	}{
		{"plain words", "Harbour & Co", "Harbour & Co", true},
		{"accents and other scripts", "Café 港", "Café 港", true},
		{"an emoji built with a joiner", family, family, true},
		{"nothing", "", "", true},
		{"a tab", "a\tb", "a b", false},
		{"a newline", "a\nb", "a b", false},
		{"an escape", "a\x1b[31m", "a [31m", false},
		{"a bidi override", "a" + bidiOverride + "b", "a b", false},
		{"a byte that is not UTF-8", "a\xffb", "a b", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := printable.Text(tt.text); got != tt.want {
				t.Errorf("Text(%q) = %v, want %v", tt.text, got, tt.want)
			}
			if got := printable.Blanked(tt.text); got != tt.blanked {
				t.Errorf("Blanked(%q) = %q, want %q", tt.text, got, tt.blanked)
			}
		})
	}
}

func TestPrintablePackage_DependsOnTheStandardLibraryAlone(t *testing.T) {
	for _, lane := range sourceguardtest.Lanes() {
		sourceguardtest.AssertDepsWithin(t, "github.com/leeovery/portal/internal/printable", nil, sourceguardtest.ForbiddingThirdParty(), lane)
	}
}
