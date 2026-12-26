package tui

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var cutAlphabet = append([]string{"1️⃣", "#️⃣", "漢", "👩‍💻", "🇬🇧", "❤️", "é"}, wrapAlphabet...)

func randomText(rng *rand.Rand, of []string, most int) string {
	var b strings.Builder
	for range rng.IntN(most) {
		b.WriteString(of[rng.IntN(len(of))])
	}
	return b.String()
}

// What is left is measured as it is drawn: never wider than its room, short of
// it only by a character that wouldn't fit, and the start of the text.
func TestCutCells(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	for range 50_000 {
		text, room, tail := randomText(rng, cutAlphabet, 30), rng.IntN(20), []string{"", "…"}[rng.IntN(2)]
		got := cutCells(text, room, tail)
		w := ansi.StringWidth(got)
		if w > room {
			t.Fatalf("cutCells(%q, %d, %q) = %q, %d cells", text, room, tail, got, w)
		}
		if ansi.StringWidth(text) <= room {
			if got != text {
				t.Fatalf("cutCells(%q, %d, %q) = %q, want it whole", text, room, tail, got)
			}
			continue
		}
		if room > 0 && w < room-1 {
			t.Fatalf("cutCells(%q, %d, %q) = %q, %d cells, wasting more than one", text, room, tail, got, w)
		}
		if shown := strings.TrimSuffix(ansi.Strip(got), tail); !strings.HasPrefix(ansi.Strip(text), shown) {
			t.Fatalf("cutCells(%q, %d, %q) shows %q, not its start", text, room, tail, shown)
		}
	}
}
