package tui

import (
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

func TestAnyGroupsExist(t *testing.T) {
	tests := []struct {
		name    string
		catalog project.Catalog
		want    bool
	}{
		{"nothing at all", project.Catalog{}, false},
		{"projects in no group", project.Catalog{Projects: []project.Project{{Path: "/a", Name: "A"}}}, false},
		{"a project's own group", project.Catalog{Projects: []project.Project{{Path: "/a", Name: "A", Group: "work"}}}, true},
		{"a group with no project in it", project.Catalog{Groups: []project.Group{{Name: "work"}}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := anyGroupsExist(tt.catalog); got != tt.want {
				t.Errorf("anyGroupsExist(%+v) = %v, want %v", tt.catalog, got, tt.want)
			}
		})
	}
}

func TestByGroupWithNoGroupsSignpost(t *testing.T) {
	t.Run("shows the No groups yet signpost in By Group mode with no groups anywhere", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		m := newRebuildTestModel(t, prefs.ModeByGroup, sessions, projects)
		m.rebuildSessionList()

		if !m.noGroupsSignpost {
			t.Fatalf("noGroupsSignpost = false, want true (no groups anywhere in By Group mode)")
		}
		if !strings.Contains(m.View().Content, "No groups yet") {
			t.Errorf("rendered view does not contain %q:\n%s", "No groups yet", m.View().Content)
		}
	})

	t.Run("renders the plain flat session list under the signpost (no No group heading)", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}, {Name: "portal-def", Dir: dir}}

		m := newRebuildTestModel(t, prefs.ModeByGroup, sessions, projects)
		m.rebuildSessionList()

		got := m.sessionList.Items()
		want := ToListItems(sessions)
		if len(got) != len(want) {
			t.Fatalf("len(items) = %d, want %d (plain flat slice)", len(got), len(want))
		}
		for i := range want {
			gi := asSessionItem(t, got[i])
			if gi != asSessionItem(t, want[i]) {
				t.Errorf("item %d = %+v, want flat %+v", i, gi, want[i])
			}
			if gi.GroupKey != "" || gi.GroupHeading != "" || gi.CatchAll {
				t.Errorf("item %d is grouped (key=%q heading=%q catchAll=%v), want flat",
					i, gi.GroupKey, gi.GroupHeading, gi.CatchAll)
			}
		}
		if strings.Contains(m.View().Content, noGroupHeading+" ") {
			t.Errorf("rendered view contains %q heading, want plain flat list:\n%s", noGroupHeading, m.View().Content)
		}
	})

	t.Run("advances By Group to Flat with one s press from the signposted state", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}
		persister := &fakeModePersister{}

		m := newSwitchViewTestModel(t, prefs.ModeByGroup, persister, sessions, projects)
		if !m.noGroupsSignpost {
			t.Fatalf("setup invariant: noGroupsSignpost = false, want true (signposted By Group state)")
		}

		updated, _ := m.Update(keyS)
		mm := updated.(Model)
		if mm.sessionListMode != prefs.ModeFlat {
			t.Errorf("sessionListMode = %v, want ModeFlat (one s advances signposted By Group to Flat)", mm.sessionListMode)
		}
		if mm.noGroupsSignpost {
			t.Errorf("noGroupsSignpost = true after advancing to Flat, want false (cleared on rebuild)")
		}
		if strings.Contains(mm.View().Content, "No groups yet") {
			t.Errorf("signpost still rendered in Flat mode:\n%s", mm.View().Content)
		}
	})

	t.Run("shows the signpost when reopening in persisted By Group with no groups", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		m := newRebuildTestModel(t, prefs.ModeByGroup, sessions, projects)
		m.rebuildSessionList()

		if !m.noGroupsSignpost {
			t.Fatalf("noGroupsSignpost = false on reopen-persisted By Group with no groups, want true")
		}
		if !strings.Contains(m.View().Content, "No groups yet") {
			t.Errorf("rendered view does not contain %q:\n%s", "No groups yet", m.View().Content)
		}
		got := m.sessionList.Items()
		want := ToListItems(sessions)
		if len(got) != len(want) {
			t.Fatalf("len(items) = %d, want %d (plain flat slice)", len(got), len(want))
		}
		for i := range want {
			if asSessionItem(t, got[i]) != asSessionItem(t, want[i]) {
				t.Errorf("item %d not flat: %+v", i, asSessionItem(t, got[i]))
			}
		}
	})

	t.Run("does not show the signpost when a group exists", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal", Group: "work"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		m := newRebuildTestModel(t, prefs.ModeByGroup, sessions, projects)
		m.rebuildSessionList()

		if m.noGroupsSignpost {
			t.Errorf("noGroupsSignpost = true with a group there, want false (normal By Group grouping)")
		}
		if strings.Contains(m.View().Content, "No groups yet") {
			t.Errorf("signpost rendered when a group exists:\n%s", m.View().Content)
		}
		want := buildByGroup(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)
		if len(m.sessionList.Items()) != len(want) {
			t.Errorf("len(items) = %d, want %d (normal By Group build)", len(m.sessionList.Items()), len(want))
		}
	})

	t.Run("does not show the signpost when every live session is in a group", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal", Group: "work"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		m := newRebuildTestModel(t, prefs.ModeByGroup, sessions, projects)
		m.rebuildSessionList()

		if m.noGroupsSignpost {
			t.Errorf("noGroupsSignpost = true with every session in a group, want false")
		}
		if strings.Contains(m.View().Content, "No groups yet") {
			t.Errorf("signpost rendered with every session in a group:\n%s", m.View().Content)
		}
		if strings.Contains(m.View().Content, noGroupHeading+" ") {
			t.Errorf("No group heading rendered with every session in a group:\n%s", m.View().Content)
		}
		for _, si := range sessionRows(m.sessionList.Items()) {
			if si.CatchAll {
				t.Errorf("found a CatchAll item; every session is in a group")
			}
		}
		for _, h := range headerRows(m.sessionList.Items()) {
			if h.Heading == noGroupHeading {
				t.Errorf("found a No group header; every session is in a group")
			}
		}
	})
}
