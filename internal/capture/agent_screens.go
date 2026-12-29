package capture

import (
	"fmt"
	"strings"
	"time"
)

// The screen of a coding agent, as the scenarios' sessions show one, drawn in the
// terminal's own sixteen colours.

func painted(sgr, text string) string { return "\x1b[" + sgr + "m" + text + "\x1b[0m" }

func bold(text string) string  { return painted("1", text) }
func faint(text string) string { return painted("2", text) }

// Every row but a rule keeps a cell clear at its left.

// said is what the user told an agent, which it shows after its prompt's mark.
func said(text string) string { return " " + painted("36", "❯") + " " + bold(text) + "\n\n" }

// step is something an agent did, and what came of it.
func step(did, to, result string) string {
	return " " + painted("32", "●") + " " + bold(did) + " " + to + "\n   " + faint("⎿ "+result) + "\n"
}

// tells is what an agent says, each row after its mark.
func tells(rows ...string) string {
	return " ● " + strings.Join(rows, "\n   ") + "\n\n"
}

// choice is a question an agent asks, and its two answers, the first highlighted.
func choice(question, first, second string) string {
	return "   " + bold(question) + "\n\n   " + painted("36", "❯ 1. "+first) + "\n     2. " + second + "\n\n"
}

// workingLine is the row an agent at work keeps turning, at into it.
func workingLine(doing string, at time.Duration) string {
	turning := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	mark := turning[int(at/turnEvery)%len(turning)]
	return " " + painted("33", mark+" "+doing+"…") + faint(fmt.Sprintf(" %ds", int(at.Seconds()))) + "\n\n"
}

// inputLine is where an agent takes what is typed, between two rules.
func inputLine(text string) string {
	rule := faint(strings.Repeat("─", harnessSize.Width))
	return rule + "\n " + painted("36", "❯") + " " + text + "\n" + rule
}

// typing is what is typed in an input line so far, and its cursor.
func typing(typed string) string { return inputLine(typed + blockCursor) }

// diff is rows, each after its line's number and led by what the edit did to it, from
// the line numbered first.
func diff(first int, rows ...string) string {
	var out strings.Builder
	line := first
	for _, row := range rows {
		numbered := fmt.Sprintf("%2d %s", line, row)
		switch row[0] {
		case '-':
			numbered = painted("31", numbered)
		case '+':
			numbered = painted("32", numbered)
			line++
		default:
			numbered = faint(numbered)
			line++
		}
		out.WriteString("     " + numbered + "\n")
	}
	return out.String()
}
