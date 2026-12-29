package capture

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/tui"
)

// portal-agents, the README's lead: coding agents at work, one that needs an answer,
// and a restart its conversation comes back from.

// asker is the session the scenario follows.
const asker = "api-Hq8sWd"

// When portal-agents' cues come, in seconds: its agent asks something, and the Mac
// restarts; and in the act after, the bootstrap completes.
const (
	agentAsks       = 2.5
	macRestarts     = 15
	agentsCompletes = 1.3
)

// agentsScenario opens on the list by state, the highlight on asker, which asks
// something at 2.5. demo/portal-agents.tape presses ␣ at 4 to preview it, ⏎ at 6.5 to
// open it, and 1 and ⏎ at 7.9 and 8.3 to answer. Its agent's edit lands 0.8 after the
// answer, its tests begin 0.9 after that, and it is done 3.3 after that, at 13.3. The
// tape presses Alt+D before then, at 11.6, so it is seen to finish from the list. The
// Mac restarts at 15. In the new terminal the tape types x and ⏎ at 16.2 and 16.5,
// goes down to asker from 19.8, opens it at 21.1, and types what is next from 22.9.
func agentsScenario() Scenario {
	return Scenario{
		Name: "portal-agents", Size: harnessSize,
		act: act{
			world: agentsWorld, histories: agentsHistories,
			beats: map[string][]beat{asker: {
				{screen: looksIntoIt},
				{after: offset(agentAsks), mark: agents.Asking, screen: asks},
				{on: "enter", mark: agents.Working, screen: isAnswered},
				{after: offset(0.8), mark: agents.Working, screen: hasEdited},
				{after: offset(0.9), mark: agents.Working, screen: runsTheTests},
				{after: offset(3.3), mark: agents.Waiting, screen: isDone},
			}},
		},
		restart: &restart{
			at:       offset(macRestarts),
			greeting: "Last login: Thu Dec 24 12:04:36 on console",
			then: act{
				world: agentsRestartedWorld, histories: agentsHistories,
				boot: []bootCue{
					checks(0.3), saverStep(0.35, 2), saverStep(0.4, 3), saverStep(0.95, 4),
					restoreDone(1), latchWritten(1.1), completes(agentsCompletes),
				},
				restoredAt: offset(agentsCompletes),
				beats: map[string][]beat{asker: {
					{screen: cameBack},
					{on: opens, mark: agents.Shell, screen: cameBack},
					{after: offset(0.6), mark: agents.Idle, screen: isDone, prose: true},
					{on: "enter", mark: agents.Working, screen: opensThePullRequest},
				}},
			},
		},
	}
}

// agentSession is a session as Portal names one: its project's name and id, and the
// label it shows in place of that, where it has one.
func agentSession(place, id, label string, state agents.Doing) tui.Session {
	s := designedSession(place, path.Base(place)+"-"+id, state, false)
	s.Label = label
	return s
}

// agentsSessions are a day's work with coding agents: a session or more in every state,
// and some left asleep.
func agentsSessions() []tui.Session {
	server := being(agents.Unheard, 5*time.Hour)
	server.Program = "npm"
	sessions := []tui.Session{
		agentSession("orchard/shop", "q7KpVe", "", being(agents.Asking, 2*time.Minute)),
		agentSession("harbour/api", "Rf4TmZ", "", being(agents.Waiting, 12*time.Minute)),
		agentSession("harbour/docs", "2nVbLw", "", being(agents.Waiting, time.Hour)),
		agentSession("orchard/shop", "Xe6JbN", "refund emails", being(agents.Waiting, 26*time.Minute)),
		agentSession("harbour/api", "Hq8sWd", "", being(agents.Working, 4*time.Minute)),
		agentSession("harbour/web", "Gc5YvR", "billing page", being(agents.Working, 21*time.Minute)),
		agentSession("lumen/search", "9cRjXa", "", being(agents.Working, time.Minute)),
		agentSession("harbour/web", "m3TzYk", "", being(agents.Working, 9*time.Minute)),
		agentSession("harbour/infra", "Lw5uNe", "", being(agents.Idle, 3*time.Hour)),
		agentSession("harbour/web", "Ks2dVf", "", server),
		agentSession("orchard/data", "pB6tGh", "", being(agents.Shell, 40*time.Minute)),
	}
	for i := range sessions {
		sessions[i].Attached = slices.Contains([]string{"api-Rf4TmZ", "shop-Xe6JbN", asker, "web-Gc5YvR", "web-m3TzYk", "web-Ks2dVf"}, sessions[i].Name)
	}
	for _, s := range []struct {
		place, id, label string
		age              time.Duration
	}{
		{"harbour/api", "2kVnPz", "", day},
		{"harbour/api", "7tWxLq", "", 3 * day},
		{"harbour/docs", "Yb5KcR", "", 6 * day},
		{"orchard/data", "Fs8DmH", "import clean-up", 2 * day},
		{"quill", "8sTfBe", "", 7 * time.Hour},
		{"relay", "Nc3HyV", "", 4 * day},
		{"tessera", "Jd6RwQ", "", 9 * day},
	} {
		asleep := agentSession(s.place, s.id, s.label, being(agents.Shell, s.age))
		asleep.Asleep = true
		sessions = append(sessions, asleep)
	}
	return sessions
}

// agentsWorld is those sessions by state, the highlight on asker.
func agentsWorld() *Fixture {
	return &Fixture{
		name:          "agents",
		Lister:        &fakeLister{sessions: agentsSessions()},
		projectStore:  designedProjects(),
		projectEditor: fakeProjectEditor{},
		aliasEditor:   fakeAliasEditor{},
		initialMode:   prefs.ModeByState,
		initialCursor: asker,
	}
}

// agentsRestartedWorld is the same sessions as a restart leaves them a few minutes on,
// all asleep, asker having waited since.
func agentsRestartedWorld() *Fixture {
	fx := agentsWorld()
	fx.initialCursor = ""
	fx.stop = tui.Stop{At: fixtureNow.Add(3 * time.Minute), Restarted: true, Untold: true}
	fx.asOf = fixtureNow.Add(5 * time.Minute)
	fx.Lister.change(asker, func(s *tui.Session) { s.Doing = being(agents.Waiting, 0) })
	for i := range fx.Lister.sessions {
		s := &fx.Lister.sessions[i]
		s.Asleep, s.Attached = true, false
	}
	return fx
}

// What the agents' screens are drawn in: the terminal's own sixteen colours.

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

// The conversation in asker, as far as each of its beats has it.

var (
	reads = said("Some customers are charged twice for one order. Find out why.") +
		step("Read", "jobs/invoice.go", "84 lines") +
		step("Read", "jobs/retry.go", "51 lines") + "\n"

	finds = reads + tells(
		"Found it. When the mailer times out, the retry writes",
		"the invoice again, though the first was saved already.",
	)

	question = "   " + bold("Which fix do you want?") + "\n\n" +
		"   " + painted("36", "❯ 1. Give each invoice a key, and skip one already written") + "\n" +
		"     2. Ask the mailer first whether it was sent\n\n"

	answered = finds + said("Give each invoice a key, and skip one already written")

	// Sound Go: the store refuses a key it has, so two writes at once still leave one.
	edited = answered + step("Edit", "jobs/invoice.go", "6 lines added, 1 removed") + diff(41,
		"  inv := newInvoice(order)",
		"- return w.store.Insert(ctx, inv)",
		"+ inv.Key = \"order-\" + order.ID",
		"+ err := w.store.Insert(ctx, inv)",
		"+ if errors.Is(err, store.ErrKeyTaken) {",
		"+     return nil // Already written.",
		"+ }",
		"+ return err",
	) + "\n"

	fixed = edited + step("Run", "go test ./jobs", "ok, 23 tests passed") + "\n" + tells(
		"Fixed. Each invoice has a key made from its order, so the",
		"retry finds the first one and stops. The tests pass.",
	)

	fixedAsSaved = fixed + inputLine("") + "\n"
)

func looksIntoIt(at time.Duration, typed string) string {
	return reads + workingLine("Following the retry", at) + typing(typed)
}

func asks(_ time.Duration, typed string) string { return finds + question + typing(typed) }

func isAnswered(at time.Duration, typed string) string {
	return answered + workingLine("Working", at) + typing(typed)
}

func hasEdited(at time.Duration, typed string) string {
	return edited + workingLine("Working", at) + typing(typed)
}

func runsTheTests(at time.Duration, typed string) string {
	return edited + " " + painted("33", "●") + " " + bold("Run") + " go test ./jobs\n\n" +
		workingLine("Running the tests", at) + typing(typed)
}

func isDone(_ time.Duration, typed string) string { return fixed + typing(typed) }

// cameBack is the scrollback Portal writes back before the resume command draws. Portal
// says nothing of that command, so neither does this.
func cameBack(time.Duration, string) string { return fixedAsSaved + blockCursor }

func opensThePullRequest(at time.Duration, typed string) string {
	return fixed + said("Good. Open a pull request.") + workingLine("Pushing the branch", at) + typing(typed)
}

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

// agentsHistories are what a preview shows of asker once it's asleep, and of the
// sessions it passes on the way there.
var agentsHistories = map[string]string{
	asker: fixedAsSaved,
	"api-2kVnPz": said("Add a limit to how often a key can call us.") +
		step("Read", "http/keys.go", "120 lines") +
		step("Edit", "http/limit.go", "38 lines added") +
		step("Run", "go test ./http", "ok, 41 tests passed") + "\n" +
		tells("Done. A key gets 100 calls a minute, then a 429 that says", "when to try again.") + inputLine("") + "\n",
	"api-7tWxLq": said("Why is the first request of the day slow?") +
		step("Read", "db/pool.go", "66 lines") + "\n" +
		tells("The pool closes every connection overnight, so the first", "request opens one. Keeping two open would do it.") + inputLine("") + "\n",
}
