package programstatus_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/programstatus"
)

const (
	yes    = "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth"
	askDA1 = "\x1b[c"
)

// taken is what a Questions passes on of each of reads in turn, then of what it
// still holds, and every answer it gives.
func taken(reads ...string) (passed string, answers []string) {
	var q programstatus.Questions
	for _, read := range reads {
		p, a := q.Take([]byte(read), time.Now())
		passed += string(p)
		answers = append(answers, a...)
	}
	return passed + q.Release(), answers
}

func TestQuestionsTakesTheQuestionOutAndAnswersIt(t *testing.T) {
	for _, tt := range []struct {
		name, printed, passed string
		answers               []string
	}{
		{"ended by ST, followed by one every terminal answers", "a" + osc("?", st) + askDA1 + "b", "a" + askDA1 + "b", []string{yes + st}},
		{"ended by BEL, answered as it asked", osc("?", bel) + askDA1, askDA1, []string{yes + bel}},
		{"asked twice, back to back", osc("?", st) + osc("?", bel), "", []string{yes + st, yes + bel}},
		{"asked straight after a sequence broken off", "\x1b]7501;?\x1b]7501;?" + st, "\x1b]7501;?", []string{yes + st}},
		{"asked straight after an escape", "\x1b" + osc("?", st), "\x1b", []string{yes + st}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for cut := range len(tt.printed) + 1 {
				if passed, answers := taken(tt.printed[:cut], tt.printed[cut:]); passed != tt.passed || !slices.Equal(answers, tt.answers) {
					t.Fatalf("cut at %d it passed %q and answered %q, want %q and %q", cut, passed, answers, tt.passed, tt.answers)
				}
			}
		})
	}
}

func TestQuestionsPassesEverythingElseByteForByte(t *testing.T) {
	for _, printed := range []string{
		"", "plain", "\x1b", "\x1b\x1b\x1b", osc("state=working", st), osc("state=done", bel),
		osc("?:x=1", st), osc("??", st), "\x1b]7501;? " + st, "\x1b]7501;?\x1b[c", "\x1b]7501", "\x1b]7502;?\a", "\x00\xff\x1b]\x9c",
	} {
		if passed, answers := taken(printed); passed != printed || len(answers) != 0 {
			t.Errorf("of %q it passed %q and answered %q, want it whole and unanswered", printed, passed, answers)
		}
		if passed, answers := taken(strings.Split(printed, "")...); passed != printed || len(answers) != 0 {
			t.Errorf("of %q a byte at a time it passed %q and answered %q, want it whole and unanswered", printed, passed, answers)
		}
	}
}

func TestQuestionsHoldsOnlyWhatCouldBecomeTheQuestion(t *testing.T) {
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	later := at.Add(time.Second)
	for _, tt := range []struct {
		name          string
		first, second string
		passed        string
		held          time.Time
	}{
		{"nothing of plain output", "plain", "", "plain", time.Time{}},
		{"the start of the question, from when it was first read", "a\x1b]75", "01;?", "a", at},
		{"an escape that ends the output", "a\x1b", "", "a", at},
		{"nothing once another sequence is told", "a\x1b", "[31m", "a\x1b[31m", time.Time{}},
		{"the last escape alone, from when it was read", "\x1b]7501;?\x1b", "]", "\x1b]7501;?", later},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var q programstatus.Questions
			first, _ := q.Take([]byte(tt.first), at)
			passed := string(first)
			second, _ := q.Take([]byte(tt.second), later)
			passed += string(second)

			if held := q.Held(); passed != tt.passed || !held.Equal(tt.held) {
				t.Errorf("passed %q, holding since %v; want %q and %v", passed, held, tt.passed, tt.held)
			}
			if whole := passed + q.Release(); whole != tt.first+tt.second {
				t.Errorf("with what it released it passed %q, want %q", whole, tt.first+tt.second)
			}
			if held := q.Held(); !held.IsZero() {
				t.Errorf("holding since %v once released, want nothing held", held)
			}
		})
	}
}

// questioned is the question as a search of the whole output finds it.
var questioned = regexp.MustCompile("\x1b\\]7501;\\?(\a|\x1b\\\\)")

func FuzzQuestions(f *testing.F) {
	f.Add([]byte("a"+osc("?", st)+askDA1), uint64(1))
	f.Add([]byte("\x1b]7501;?\x1b\x1b]7501;?\a"), uint64(2))
	f.Fuzz(func(t *testing.T, p []byte, seed uint64) {
		passed, answers := taken(split(p, seed)...)

		if want := string(questioned.ReplaceAll(p, nil)); passed != want {
			t.Errorf("of %q it passed %q, want %q", p, passed, want)
		}
		if want := len(questioned.FindAll(p, -1)); len(answers) != want {
			t.Errorf("of %q it answered %d times, want %d", p, len(answers), want)
		}
	})
}
