package spawn

import (
	"fmt"
	"strings"
)

func QuoteJoin(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = "'" + name + "'"
	}
	return strings.Join(quoted, ", ")
}

// namesAre is names said to be state, such as "'a', 'b' are gone".
func namesAre(names []string, state string) string {
	verb := "are"
	if len(names) == 1 {
		verb = "is"
	}
	return QuoteJoin(names) + " " + verb + " " + state
}

// PartialFailureMessage's othersOpened selects the genuine-partial wording over
// the total-failure one.
func PartialFailureMessage(failed []string, othersOpened bool) string {
	if othersOpened {
		return fmt.Sprintf("%s failed to open — others left open", QuoteJoin(failed))
	}
	return fmt.Sprintf("%s failed to open — nothing opened", QuoteJoin(failed))
}

// UnsureTerminal is why an unsure identity opens nothing, for every surface
// that says so.
const UnsureTerminal = "can't tell which terminal Portal is running in"

// UnsupportedNoopMessage names the bundle id for a non-NULL identity: it is the
// terminals.json key the user needs.
func UnsupportedNoopMessage(id Identity) string {
	switch {
	case id.Unsure:
		return UnsureTerminal + " — nothing opened"
	case id.IsNull():
		return "can't open new windows over a remote connection — nothing opened"
	}
	return fmt.Sprintf("can't open new windows in %s · %s — nothing opened", id.Name, id.BundleID)
}

// UnsupportedNoopNotice is UnsupportedNoopMessage on one line of a phone, for the
// picker: its band names the terminal's bundle id.
func UnsupportedNoopNotice(id Identity) string {
	if id.IsNull() {
		return UnsupportedNoopMessage(id)
	}
	return fmt.Sprintf("can't open new windows in %s — nothing opened", id.Name)
}
