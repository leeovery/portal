package resolver_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/resolver"
)

// fakeResuming gives sessions as they stand, the programs of those named in ended having ended.
type fakeResuming struct {
	sessions []resolver.Resumable
	ended    []string
	err      error
	asked    []string
}

func (f *fakeResuming) Resumable() ([]resolver.Resumable, error) { return f.sessions, f.err }

func (f *fakeResuming) Ended(name string) bool {
	f.asked = append(f.asked, name)
	return slices.Contains(f.ended, name)
}

type keepsNone struct{}

func (keepsNone) IsKept(string) (bool, error)  { return false, nil }
func (keepsNone) KeptNames() ([]string, error) { return nil, nil }

func resolvesResuming(f *fakeResuming) *resolver.QueryResolver {
	return resolver.NewQueryResolver(nil, nil, nil, nil).WithKept(keepsNone{}).WithResuming(f)
}

func TestResolveResumingPin_MatchesAWholeWordOfTheCommand(t *testing.T) {
	const word = "3f9c-11"
	for _, tc := range []struct {
		name, command string
		want          bool
	}{
		{"bare", "agent --resume 3f9c-11", true},
		{"quoted", "agent --resume '3f9c-11'", true},
		{"double quoted, in a longer line", `cd "/work/api" && agent --resume "3f9c-11"; ls`, true},
		{"a longer id that starts with it", "agent --resume 3f9c-112", false},
		{"part of a quoted word", "agent 'about 3f9c-11'", false},
		{"another case", "agent --resume 3F9C-11", false},
		{"a command that won't split", "agent --resume 3f9c-11 'oops", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeResuming{sessions: []resolver.Resumable{{Name: "api", Command: tc.command}}}

			got, err := resolvesResuming(f).ResolveResumingPin(word)

			if !tc.want {
				if !errors.Is(err, resolver.ErrNoneResuming) {
					t.Errorf("ResolveResumingPin(%q) over %q = %v, %v; want ErrNoneResuming", word, tc.command, got, err)
				}
				return
			}
			if want := (&resolver.SessionResult{Name: "api", Domain: resolver.DomainResuming}); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("ResolveResumingPin(%q) over %q = %v, %v; want %v", word, tc.command, got, err, want)
			}
		})
	}
}

func TestResolveResumingPin_TakesTheFirstStillThere(t *testing.T) {
	f := &fakeResuming{ended: []string{"first"}, sessions: []resolver.Resumable{
		{Name: "other", Command: "agent 9"}, {Name: "first", Command: "agent 1"},
		{Name: "second", Asleep: true, Command: "agent 1"}, {Name: "third", Asleep: true, Command: "agent 1"},
	}}

	got, err := resolvesResuming(f).ResolveResumingPin("1")
	if want := (&resolver.KeptResult{Name: "second"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ResolveResumingPin = %v, %v; want %v", got, err, want)
	}
	if !slices.Equal(f.asked, []string{"first"}) {
		t.Errorf("asked whether the programs of %q had ended, want the running match alone", f.asked)
	}

	// A session kept no longer as it is brought back is looked for again so.
	if got, err := resolvesResuming(f).WithKept(nil).ResolveResumingPin("1"); !errors.Is(err, resolver.ErrNoneResuming) {
		t.Errorf("ResolveResumingPin keeping none = %v, %v; want ErrNoneResuming", got, err)
	}
}

func TestResolveResumingPin_AFailedReadIsNoMiss(t *testing.T) {
	unread := errors.New("unreadable")
	got, err := resolvesResuming(&fakeResuming{err: unread}).ResolveResumingPin("1")
	if !errors.Is(err, unread) || errors.Is(err, resolver.ErrNoneResuming) {
		t.Errorf("ResolveResumingPin = %v, %v; want the read's own failure", got, err)
	}
}
