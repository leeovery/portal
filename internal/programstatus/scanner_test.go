package programstatus_test

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/programstatus"
)

// osc is a report's sequence around body, ended by terminator.
func osc(body, terminator string) string { return "\x1b]7501;" + body + terminator }

const (
	st  = "\x1b\\"
	bel = "\a"
)

// heard is what a Scanner hands on of each of reads in turn.
func heard(reads ...string) []programstatus.Report {
	var s programstatus.Scanner
	var got []programstatus.Report
	for _, read := range reads {
		s.Scan([]byte(read), func(r programstatus.Report) { got = append(got, r) })
	}
	return got
}

func report(state programstatus.State, id string) programstatus.Report {
	return programstatus.Report{State: state, ID: id}
}

func b64(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

func TestScannerReadsAReport(t *testing.T) {
	idle := []programstatus.Report{report(programstatus.Idle, "")}
	for _, tt := range []struct {
		name, body string
		want       []programstatus.Report
	}{
		{"of each state", "state=idle", idle},
		{"of a record of its own", "state=blocked:id=build/test-1.a_b+c", []programstatus.Report{report(programstatus.Blocked, "build/test-1.a_b+c")}},
		{"with its words", "state=done:app=brew:title=" + b64("Brew") + ":msg=" + b64("Upgraded 12 packages"), []programstatus.Report{report(programstatus.Done, "")}},
		{"with its words unpadded", "state=done:msg=" + strings.TrimRight(b64("Upgraded 12"), "="), []programstatus.Report{report(programstatus.Done, "")}},
		{"with whitespace around its keys and values", " state = idle : app = brew ", idle},
		{"with a key repeated, the last standing", "state=working:state=idle", idle},
		{"with keys this doesn't know", "state=idle:colour=red:x=1", idle},
		{"with pairs malformed, each skipped", "state=idle:nonsense:=x:APP=y:app=a~b:progress=lots", idle},
		{"clearing one record", "state=clear:id=us-east", []programstatus.Report{report(programstatus.Clear, "us-east")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, terminator := range []string{st, bel} {
				if got := heard(osc(tt.body, terminator)); !slices.Equal(got, tt.want) {
					t.Errorf("heard(%q) = %v, want %v", osc(tt.body, terminator), got, tt.want)
				}
			}
		})
	}
}

func TestScannerDropsAReportWholeAndHearsTheNext(t *testing.T) {
	next := osc("state=idle", st)
	want := []programstatus.Report{report(programstatus.Idle, "")}
	long := strings.Repeat("a", 5000)
	for _, tt := range []struct{ name, printed string }{
		{"with no state", osc("app=brew", st)},
		{"empty", osc("", st)},
		{"of a state this doesn't know", osc("state=napping", st)},
		{"that is the question", osc("?", st)},
		{"whose id is empty", osc("state=blocked:id=", st)},
		{"whose id has an empty segment", osc("state=blocked:id=a//b", st)},
		{"whose id has a byte no id has", osc("state=blocked:id=a~b", st)},
		{"whose id has a segment too long", osc("state=blocked:id="+strings.Repeat("a", 33), st)},
		{"whose id is too deep", osc("state=blocked:id="+strings.Repeat("a/", 8)+"a", st)},
		{"whose id is too long", osc("state=blocked:id="+strings.Repeat(strings.Repeat("a", 31)+"/", 4)+"a", st)},
		{"with a key too long", osc("state=blocked:"+strings.Repeat("k", 17)+"=1", st)},
		{"with an app too long", osc("state=blocked:app="+strings.Repeat("a", 33), st)},
		{"with a message too long", osc("state=blocked:msg="+b64(strings.Repeat("m", 2049)), st)},
		{"with a title too long", osc("state=blocked:title="+b64(strings.Repeat("t", 193)), st)},
		{"whose message is no base64", osc("state=blocked:msg=a", st)},
		{"whose message is not UTF-8", osc("state=blocked:msg="+b64("\xff\xfe"), st)},
		{"whose message holds a control character", osc("state=blocked:msg="+b64("run\x1b[2J"), st)},
		{"whose title holds a C1 control", osc("state=blocked:title="+b64("a\u0085b"), st)},
		{"over the limit", osc("state=blocked:x="+long, st)},
		{"over the limit and never finished", osc("state=blocked:x="+long, "")},
		{"never finished", osc("state=blocked", "")},
		{"never finished, its terminator half written", osc("state=blocked", "\x1b")},
		{"cut short by a cancel", osc("state=blocked", "\x18")},
		{"broken off by another sequence", osc("state=bloc", "\x1b[31mred")},
		{"of another sequence's number", "\x1b]7502;state=blocked" + st},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := heard(tt.printed + next); !slices.Equal(got, want) {
				t.Errorf("heard(%.80q then idle) = %v, want the next alone, %v", tt.printed, got, want)
			}
		})
	}
}

func TestScannerHoldsAReportToTheLimitExactly(t *testing.T) {
	// A report's opener is 7 bytes, and x= pads an unknown key.
	sized := func(size int, terminator string) string {
		const body = "state=done:x="
		return osc(body+strings.Repeat("a", size-7-len(body)-len(terminator)), terminator)
	}
	for _, terminator := range []string{st, bel} {
		if got := heard(sized(4096, terminator)); len(got) != 1 {
			t.Errorf("a report of 4096 bytes ended %q was heard %d times, want once", terminator, len(got))
		}
		if got := heard(sized(4097, terminator)); len(got) != 0 {
			t.Errorf("a report of 4097 bytes ended %q was heard as %v, want it dropped", terminator, got)
		}
	}
}

func TestScannerHearsAFullResetAsAClearOfEverything(t *testing.T) {
	want := []programstatus.Report{report(programstatus.Working, "a"), report(programstatus.Clear, ""), report(programstatus.Idle, "")}
	if got := heard(osc("state=working:id=a", st) + "text\x1bc" + osc("state=idle", bel)); !slices.Equal(got, want) {
		t.Errorf("heard = %v, want %v", got, want)
	}
	if got := heard("\x1b[c\x1b(c]c"); len(got) != 0 {
		t.Errorf("a c in other sequences was heard as %v, want nothing", got)
	}
}

// printed is a screenful with reports in every kind of company.
var printed = "plain " + osc("state=working:msg="+b64("Syncing photos"), st) + osc("state=blocked:id=a/b", bel) +
	"\x1b[1mbold\x1b[0m\x1b]0;a title\a" + osc("state=broken", st) + osc("state=done", "") + osc("state=clear:id=a", st) +
	osc("?", bel) + osc("state=idle:x="+strings.Repeat("y", 4200), st) + "\x1bc" + osc("state=done", st) + "$ "

func TestScannerHearsTheSameHoweverItsReadsAreSplit(t *testing.T) {
	want := []programstatus.Report{
		report(programstatus.Working, ""), report(programstatus.Blocked, "a/b"), report(programstatus.Clear, "a"),
		report(programstatus.Clear, ""), report(programstatus.Done, ""),
	}
	if got := heard(printed); !slices.Equal(got, want) {
		t.Fatalf("heard whole = %v, want %v", got, want)
	}
	for cut := range len(printed) {
		if got := heard(printed[:cut], printed[cut:]); !slices.Equal(got, want) {
			t.Fatalf("heard cut at %d = %v, want %v", cut, got, want)
		}
	}
	if got := heard(strings.Split(printed, "")...); !slices.Equal(got, want) {
		t.Errorf("heard a byte at a time = %v, want %v", got, want)
	}
}

func FuzzScanner(f *testing.F) {
	f.Add([]byte(printed), uint64(1))
	f.Add([]byte(osc("state=blocked:id=a:msg=x", "")+osc("state=idle", st)), uint64(2))
	f.Fuzz(func(t *testing.T, p []byte, seed uint64) {
		whole := heard(string(p))
		for _, r := range whole {
			if r.State == 0 || len(r.ID) > 128 {
				t.Fatalf("heard %+v, which no report carries", r)
			}
		}
		if got := heard(split(p, seed)...); !slices.Equal(got, whole) {
			t.Errorf("heard split = %v, want %v as whole", got, whole)
		}
		// Whatever came before, the next report is heard.
		if got := heard(string(p), "\x1b"+osc("state=idle:id=next", st)); len(got) == 0 || got[len(got)-1] != report(programstatus.Idle, "next") {
			t.Errorf("after %q heard %v, want the next report last", p, got)
		}
	})
}

// split cuts p into reads at places seed picks.
func split(p []byte, seed uint64) []string {
	r := rand.New(rand.NewPCG(seed, 0))
	var reads []string
	for len(p) > 0 {
		n := 1 + r.IntN(min(len(p), 64))
		reads, p = append(reads, string(p[:n])), p[n:]
	}
	return reads
}

// manyIDs is a report of state from each of n records.
func manyIDs(n int, state string) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(osc(fmt.Sprintf("state=%s:id=n%d", state, i), bel))
	}
	return b.String()
}

func BenchmarkScanner(b *testing.B) {
	for _, bb := range []struct{ name, printed string }{
		{"plain", strings.Repeat("the quick brown fox\r\n", 200)},
		{"coloured", strings.Repeat("\x1b[31mred\x1b[0m ", 300)},
		{"reports", strings.Repeat(osc("state=working", bel), 180)},
		{"reports of new records", manyIDs(1000, "working")},
		{"clears", manyIDs(255, "working") + strings.Repeat(osc("state=clear:id=n9999", bel), 1000)},
	} {
		b.Run(bb.name, func(b *testing.B) {
			var s programstatus.Scanner
			var records programstatus.Records
			p := []byte(bb.printed)
			b.SetBytes(int64(len(p)))
			for b.Loop() {
				s.Scan(p, func(r programstatus.Report) { records.Apply(r, start) })
			}
		})
	}
}

func ExampleScanner() {
	var s programstatus.Scanner
	s.Scan([]byte("Syncing\x1b]7501;state=working:app=sync\x1b\\"), func(r programstatus.Report) { fmt.Println(r.State) })
	// Output: working
}
