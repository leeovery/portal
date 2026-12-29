package capture

import (
	"time"

	"github.com/leeovery/portal/internal/agents"
)

// snoozed is the session the tour snoozes, finds and opens again.
const snoozed = "docs-2nVbLw"

// tourScenario is the README's tour. demo/portal-tour.tape steps through the orders of
// the list, shows one group alone, previews a session that asks something and two that
// wait, snoozes the last, finds it and opens it, and starts one from the card. Its
// stills, but the theme panel's, play it too, each as far as the screen it shows.
func tourScenario() Scenario {
	return Scenario{Name: "portal-tour", Size: harnessSize, act: act{
		world: tourWorld, histories: tourHistories,
		beats: map[string][]beat{snoozed: {
			{screen: docsWait},
			{on: wakes, mark: agents.Shell, screen: docsCameBack},
			{after: offset(0.6), mark: agents.Idle, screen: docsWait, prose: true},
		}},
	}}
}

// themesScenario previews each built-in theme over the tour's sessions.
// demo/themes.tape opens the theme panel, goes through them, and closes it with Esc:
// Enter would commit, through no persister.
func themesScenario() Scenario {
	return Scenario{Name: "themes", Size: harnessSize, act: act{world: tourWorld, histories: tourHistories}, themes: previewingThemes}
}

// tourWorld is the agents' world, the highlight on the session that asks something, and
// one more asleep, whose label has the name of a group it isn't in: finding that finds it
// and the group's.
func tourWorld() *Fixture {
	fx := agentsWorld()
	fx.name, fx.initialCursor = "tour", "shop-q7KpVe"
	photos := agentSession("lumen/web", "Wd7QzM", "harbour photos", being(agents.Shell, 5*day))
	photos.Asleep = true
	fx.Lister.add(photos)
	return fx
}

// docs is the conversation in the session snoozed.
var docs = said("Write up how we take a payment, for new starters.") +
	step("Read", "docs/index.md", "40 lines") +
	step("Read", "api/payments.go", "162 lines") +
	step("Write", "docs/payments.md", "58 lines") + "\n" +
	tells(
		"Done. It follows one payment from the basket to the",
		"receipt, and says where each step is in the code.",
		"",
		"Refunds aren't in it yet. Shall I add them?",
	)

func docsWait(_ time.Duration, typed string) string { return docs + typing(typed) }

func docsCameBack(time.Duration, string) string { return tourHistories[snoozed] + blockCursor }

// tourHistories are what the sessions the tour previews show, or had saved.
var tourHistories = map[string]string{
	snoozed: docs + inputLine("") + "\n",
	"shop-q7KpVe": said("The pay button is off the screen on a small phone.") +
		step("Read", "src/checkout/Total.tsx", "94 lines") +
		step("Edit", "src/checkout/total.css", "2 lines added, 1 removed") +
		diff(18,
			"  .total {",
			"-   width: 420px;",
			"+   width: 100%;",
			"+   max-width: 420px;",
			"  }",
		) + "\n" +
		tells("It fits from 320 pixels up now. The basket has the same", "fixed width.") +
		choice("Shall I fix the basket too?", "Yes, the same way", "No, leave it as it is") + typing(""),
	"api-Rf4TmZ": said("Send a failed webhook again, up to five times.") +
		step("Read", "webhooks/send.go", "77 lines") +
		step("Edit", "webhooks/send.go", "19 lines added, 3 removed") +
		step("Run", "go test ./webhooks", "ok, 31 tests passed") + "\n" +
		tells("Done. It waits twice as long before each try, and gives", "up after the fifth.") + typing(""),
}
