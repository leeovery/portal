package tui

import (
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/theme"
)

// sessionState is the one state a session's row shows it in, in the order the
// list puts them: what needs the user first, what can't be told last.
type sessionState int

const (
	stateAsking sessionState = iota
	stateWaiting
	stateWorking
	stateIdle
	stateRunning
	stateShell
	stateAsleep
	stateNotAnswering
	// stateKilled is under a heading of its own at the foot of the list, in every order.
	stateKilled
	stateCount
)

// stateLook is how a state is drawn. The glyph alone tells it from every other,
// so it reads the same with no colour.
type stateLook struct {
	glyph, word, heading string
	// ink is the mark's and the word's, headingInk the heading's, and nameInk a
	// name's: how much its row wants the user.
	ink, headingInk, nameInk ink
}

// ink is a foreground token and whether it's drawn bold.
type ink struct {
	token func(theme.Theme) theme.Token
	bold  bool
}

func bold(token func(theme.Theme) theme.Token) ink  { return ink{token: token, bold: true} }
func plain(token func(theme.Theme) theme.Token) ink { return ink{token: token} }

func textPrimary(th theme.Theme) theme.Token     { return th.TextPrimary }
func textTertiary(th theme.Theme) theme.Token    { return th.TextTertiary }
func textMuted(th theme.Theme) theme.Token       { return th.TextMuted }
func textSubtle(th theme.Theme) theme.Token      { return th.TextSubtle }
func borderInk(th theme.Theme) theme.Token       { return th.Border }
func accentPrimary(th theme.Theme) theme.Token   { return th.AccentPrimary }
func accentKey(th theme.Theme) theme.Token       { return th.AccentKey }
func accentMode(th theme.Theme) theme.Token      { return th.AccentMode }
func accentAttention(th theme.Theme) theme.Token { return th.AccentAttention }
func statePositive(th theme.Theme) theme.Token   { return th.StatePositive }
func stateDestructive(th theme.Theme) theme.Token {
	return th.StateDestructive
}

func (s sessionState) look() stateLook {
	return [stateCount]stateLook{
		stateAsking:       {"?", "asking", "ASKING", bold(accentAttention), bold(accentAttention), bold(textPrimary)},
		stateWaiting:      {"←", "waiting", "WAITING", bold(statePositive), bold(statePositive), bold(textPrimary)},
		stateWorking:      {spinnerFrames[0], "working", "WORKING", bold(accentMode), bold(accentMode), plain(textPrimary)},
		stateIdle:         {"·", "idle", "IDLE", plain(textMuted), plain(textTertiary), plain(textTertiary)},
		stateRunning:      {"›", "running", "RUNNING", plain(textMuted), plain(textTertiary), plain(textTertiary)},
		stateShell:        {"$", "shell", "SHELL", plain(textMuted), plain(textTertiary), plain(textTertiary)},
		stateAsleep:       {"⏾", "asleep", "ASLEEP", plain(textMuted), plain(textMuted), plain(textMuted)},
		stateNotAnswering: {"!", "not answering", "NOT ANSWERING", plain(textMuted), plain(textMuted), plain(textMuted)},
		stateKilled:       {"✕", "killed", "KILLED", plain(textMuted), plain(textMuted), plain(textMuted)},
	}[s]
}

// markStates is the state each mark shows a session in.
var markStates = map[agents.Mark]sessionState{
	agents.Asking: stateAsking, agents.Waiting: stateWaiting, agents.Working: stateWorking,
	agents.Idle: stateIdle, agents.Unheard: stateRunning, agents.Shell: stateShell,
}

func (s Session) state() sessionState {
	switch {
	case s.killed():
		return stateKilled
	case s.NotAnswering:
		return stateNotAnswering
	case s.Asleep:
		return stateAsleep
	}
	return markStates[s.Doing.Mark]
}

// titleProgramCells is the most of a program's name the preview's title shows.
const titleProgramCells = 20

// word is the session's state in a word: the name of the program it runs, where
// Portal hears nothing from that.
func (s Session) word() string {
	if s.state() == stateRunning {
		return s.Doing.Program
	}
	return s.state().look().word
}

// since is when the session came to be in its state, zero when that can't be
// told.
func (s Session) since() time.Time {
	if s.NotAnswering {
		return time.Time{}
	}
	return s.Doing.Since
}

const day = 24 * time.Hour

// ageUnit is the unit an age is given in, as its word.
func ageUnit(age time.Duration) (unit time.Duration, word string) {
	switch {
	case age < time.Hour:
		return time.Minute, "minute"
	case age < day:
		return time.Hour, "hour"
	default:
		return day, "day"
	}
}

// ageLabel is how long since the session came to be in its state, as of now, or how long
// one killed is kept yet; empty when that can't be told.
func ageLabel(s Session, now time.Time) string {
	if s.killed() {
		return leftLabel(s.Killed, now)
	}
	return agoLabel(s.since(), now)
}

// agoLabel is how long since since, as of now, in one unit; empty where that is
// no time.
func agoLabel(since, now time.Time) string {
	if since.IsZero() {
		return ""
	}
	age := now.Sub(since)
	if age < time.Minute {
		return "now"
	}
	unit, word := ageUnit(age)
	return fmt.Sprintf("%d%s", age/unit, word[:1])
}

// agoWords is agoLabel as it is said in a sentence.
func agoWords(since, now time.Time) string {
	if since.IsZero() {
		return ""
	}
	age := now.Sub(since)
	if age < time.Minute {
		return "just now"
	}
	unit, word := ageUnit(age)
	if age/unit > 1 {
		word += "s"
	}
	return fmt.Sprintf("%d %s ago", age/unit, word)
}

// nextAge is when the first of sessions' ages, as drawn at from, next reads
// otherwise; zero when none ever will.
func nextAge(sessions []Session, from time.Time) time.Time {
	var next time.Time
	for _, s := range sessions {
		at := nextOlder(s.since(), from)
		if s.killed() {
			at = nextLeft(s.Killed, from)
		}
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	return next
}

// nextOlder is when an age since since, as of from, next reads otherwise, zero for none.
func nextOlder(since, from time.Time) time.Time {
	if since.IsZero() {
		return time.Time{}
	}
	age := max(from.Sub(since), 0)
	unit, _ := ageUnit(age)
	return since.Add((age/unit + 1) * unit)
}
