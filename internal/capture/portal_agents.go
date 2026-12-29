package capture

import (
	"path"
	"slices"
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

// agentsScenario opens on the list by state, the highlight on asker, whose agent soon
// asks something. demo/portal-agents.tape previews it, opens it and answers; its agent
// edits, and runs the tests; and the tape goes back to the list before that is done, so
// it is seen to finish there. The Mac restarts, whatever the keys have done by then. In
// the new terminal the tape runs Portal, goes down to asker, opens it, and types what is
// next. The tape's comments say when it presses each key.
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
					{on: wakes, mark: agents.Shell, screen: cameBack},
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
		projectStore:  agentsProjects(),
		projectEditor: fakeProjectEditor{},
		aliasEditor:   fakeAliasEditor{aliases: map[string]string{"rl": designedDir("relay"), "hw": designedDir("harbour/web")}},
		cwd:           designedDir("harbour/api"),
		initialMode:   prefs.ModeByState,
		initialCursor: asker,
	}
}

// agentsProjects are the sessions' projects, and a few that none is in now, in the
// designed world's groups.
func agentsProjects() *fakeProjectStore {
	store := designedProjects()
	store.projects = projectsOf([]cardProject{
		{place: "lumen/search", ago: time.Minute},
		{place: "harbour/web", ago: 9 * time.Minute},
		{place: "harbour/api", ago: 12 * time.Minute},
		{place: "orchard/shop", ago: 26 * time.Minute},
		{place: "orchard/data", ago: 40 * time.Minute},
		{place: "harbour/docs", ago: time.Hour},
		{place: "harbour/infra", ago: 3 * time.Hour},
		{place: "quill", ago: 7 * time.Hour},
		{place: "atelier", ago: 2 * day},
		{place: "relay", group: "orchard", ago: 4 * day},
		{place: "lumen/web", ago: 6 * day},
		{place: "tessera", ago: 9 * day},
		{place: "kiln", ago: 11 * day},
		{place: "orchard/lab", ago: 13 * day},
		{place: "loom", ago: 16 * day},
		{place: "harbour/workflows", ago: 20 * day},
	})
	return store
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

// The conversation in asker, as far as each of its beats has it.

var (
	reads = said("Some customers are charged twice for one order. Find out why.") +
		step("Read", "jobs/invoice.go", "84 lines") +
		step("Read", "jobs/retry.go", "51 lines") + "\n"

	finds = reads + tells(
		"Found it. When the mailer times out, the retry writes",
		"the invoice again, though the first was saved already.",
	)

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

func asks(_ time.Duration, typed string) string {
	return finds + choice("Which fix do you want?", "Give each invoice a key, and skip one already written", "Ask the mailer first whether it was sent") + typing(typed)
}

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
