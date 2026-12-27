package foreground

import "time"

// Jobs is what a session runs that ending the session would end: each program
// with its terminal, and then each suspended in it, the outermost of each first.
// The zero Jobs is a shell at its prompt. What runs on in the background is none
// of them, since a prompt's own helpers look just the same.
type Jobs struct {
	There []Job
	// Untold is that nothing says what has the terminal, as of another user's
	// program, which top is on macOS, and one under sudo.
	Untold bool
}

// Job is one program a session runs. Name is empty where it has none that can be
// shown, and is a script's own for whatever runs under that.
type Job struct {
	Name string
	// PID and Started are its process, which tell it from a later one of the pid.
	PID     int
	Started time.Time
	// Suspended is that it is stopped, without the terminal.
	Suspended bool
}
