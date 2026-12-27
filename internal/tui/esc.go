package tui

// escUse is what Esc does on the list before what it does for the list itself.
type escUse int

const (
	// escOwn is nothing else: it leaves a pick, then a filter, then Portal.
	escOwn escUse = iota
	escStopsOpening
	escDropsOpen
	escDismissesRefusal
	escAnswersNotice
	escClosesPreview
)

// escDoes is what the next Esc does, for the key and the footer alike: it answers the
// uppermost thing on the page. The preview is that but for what is under way and what
// still has to be read.
func (m Model) escDoes() escUse {
	_, opening := m.openingClaim()
	switch {
	case m.burstPending:
		return escStopsOpening
	case opening:
		return escDropsOpen
	case m.abortBannerText != "":
		return escDismissesRefusal
	case m.escAnswersNotice():
		return escAnswersNotice
	case m.escIsPreviews():
		return escClosesPreview
	}
	return escOwn
}

// word is what the footer calls u, empty where the footer's own word stands.
func (u escUse) word() string {
	return [...]string{
		escOwn: "", escStopsOpening: "cancel", escDropsOpen: "cancel", escDismissesRefusal: "dismiss",
		escAnswersNotice: "dismiss", escClosesPreview: "close preview",
	}[u]
}
