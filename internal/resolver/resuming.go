package resolver

import (
	"errors"
	"slices"

	"github.com/leeovery/portal/internal/shellquote"
)

// ErrNoneResuming is a word that no session's resume command has.
var ErrNoneResuming = errors.New("no session's resume command has that word")

// Resumable is a session, running or asleep, and the resume command stored for
// it.
type Resumable struct {
	Name    string
	Asleep  bool
	Command string
}

// has reports whether word is one of the words a shell reads the command as.
func (r Resumable) has(word string) bool {
	words, ok := shellquote.Words(r.Command)
	return ok && slices.Contains(words, word)
}

// ResumeLookup reads the sessions that have a resume command. An error is its
// own, never taken for there being none.
type ResumeLookup interface {
	// Resumable is those sessions, the one to open first of several leading.
	Resumable() ([]Resumable, error)
	// Ended reports whether the program the command of the running session name
	// belongs to has ended, and is false where that can't be told.
	Ended(name string) bool
}

// WithResuming is a copy of qr that finds a session by its resume command, as
// resuming reads them.
func (qr *QueryResolver) WithResuming(resuming ResumeLookup) *QueryResolver {
	c := *qr
	c.resuming = resuming
	return &c
}

// ResolveResumingPin resolves word to the first session with it, whole and in the
// same case, among the words of its resume command. A running one whose program
// has ended is passed over, as is one asleep where qr keeps no session. One that
// none has is ErrNoneResuming, whose words leave the word out for the caller to
// give.
func (qr *QueryResolver) ResolveResumingPin(word string) (QueryResult, error) {
	sessions, err := qr.resuming.Resumable()
	if err != nil {
		return nil, err
	}
	for _, s := range sessions {
		switch {
		case !s.has(word):
		case s.Asleep:
			if qr.kept != nil {
				return &KeptResult{Name: s.Name}, nil
			}
		case !qr.resuming.Ended(s.Name):
			return &SessionResult{Name: s.Name, Domain: DomainResuming}, nil
		}
	}
	return nil, ErrNoneResuming
}
