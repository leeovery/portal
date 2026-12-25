package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"charm.land/bubbles/v2/list"
	"github.com/leeovery/portal/internal/project"
)

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
}

func asSessionItem(t *testing.T, item list.Item) SessionItem {
	t.Helper()
	si, ok := item.(SessionItem)
	if !ok {
		t.Fatalf("item %v is not a SessionItem", item)
	}
	return si
}

func sessionRows(items []list.Item) []SessionItem {
	var out []SessionItem
	for _, it := range items {
		if si, ok := it.(SessionItem); ok {
			out = append(out, si)
		}
	}
	return out
}

func headerRows(items []list.Item) []HeaderItem {
	var out []HeaderItem
	for _, it := range items {
		if h, ok := it.(HeaderItem); ok {
			out = append(out, h)
		}
	}
	return out
}

func TestBuildByProject(t *testing.T) {
	t.Run("builds one item per session under its project name heading", func(t *testing.T) {
		dir := t.TempDir()
		key := project.CanonicalDirKey(dir)
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		rows := sessionRows(items)
		if len(rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(rows))
		}
		si := rows[0]
		if si.Session.Name != "portal-abc" {
			t.Errorf("Session.Name = %q, want %q", si.Session.Name, "portal-abc")
		}
		if si.GroupKey != key {
			t.Errorf("GroupKey = %q, want %q", si.GroupKey, key)
		}
		if si.GroupHeading != "Portal" {
			t.Errorf("GroupHeading = %q, want %q", si.GroupHeading, "Portal")
		}
		if si.CatchAll {
			t.Errorf("CatchAll = true, want false")
		}

		headers := headerRows(items)
		if len(headers) != 1 {
			t.Fatalf("len(headers) = %d, want 1", len(headers))
		}
		if headers[0].Heading != "Portal" || headers[0].Count != 1 {
			t.Errorf("header = (%q, %d), want (%q, 1)", headers[0].Heading, headers[0].Count, "Portal")
		}
	})

	t.Run("known-project GroupKey reuses the key returned by idx.Match", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		idx := project.NewIndex(project.Catalog{Projects: projects})
		sessions := []Session{{Name: "portal-abc", Dir: dir}}

		_, matchKey, ok := idx.Match(dir)
		if !ok {
			t.Fatalf("idx.Match(%q) ok = false, want true", dir)
		}

		items := buildByProject(sessions, idx, nil)
		rows := sessionRows(items)
		if len(rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(rows))
		}
		si := rows[0]
		if si.GroupKey != matchKey {
			t.Errorf("GroupKey = %q, want %q (key returned by idx.Match)", si.GroupKey, matchKey)
		}
	})

	t.Run("orders items by group key then session name", func(t *testing.T) {
		base := t.TempDir()
		dirA := filepath.Join(base, "a")
		dirB := filepath.Join(base, "b")
		mustMkdir(t, dirA)
		mustMkdir(t, dirB)
		keyA := project.CanonicalDirKey(dirA)
		keyB := project.CanonicalDirKey(dirB)

		projects := []project.Project{
			{Path: dirA, Name: "Alpha"},
			{Path: dirB, Name: "Bravo"},
		}
		sessions := []Session{
			{Name: "bravo-1", Dir: dirB},
			{Name: "alpha-z", Dir: dirA},
			{Name: "alpha-a", Dir: dirA},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		rows := sessionRows(items)
		if len(rows) != 3 {
			t.Fatalf("len(rows) = %d, want 3", len(rows))
		}
		wantOrder := []struct {
			key  string
			name string
		}{
			{keyA, "alpha-a"},
			{keyA, "alpha-z"},
			{keyB, "bravo-1"},
		}
		for i, want := range wantOrder {
			si := rows[i]
			if si.GroupKey != want.key || si.Session.Name != want.name {
				t.Errorf("row[%d] = (%q, %q), want (%q, %q)", i, si.GroupKey, si.Session.Name, want.key, want.name)
			}
		}

		headers := headerRows(items)
		wantHeaders := []struct {
			heading string
			count   int
		}{
			{"Alpha", 2},
			{"Bravo", 1},
		}
		if len(headers) != len(wantHeaders) {
			t.Fatalf("len(headers) = %d, want %d", len(headers), len(wantHeaders))
		}
		for i, want := range wantHeaders {
			if headers[i].Heading != want.heading || headers[i].Count != want.count {
				t.Errorf("header[%d] = (%q, %d), want (%q, %d)", i, headers[i].Heading, headers[i].Count, want.heading, want.count)
			}
		}
	})

	t.Run("forms two separate groups for two distinct dirs sharing a project name", func(t *testing.T) {
		base := t.TempDir()
		dir1 := filepath.Join(base, "code", "portal")
		dir2 := filepath.Join(base, "archive", "portal")
		mustMkdir(t, dir1)
		mustMkdir(t, dir2)
		key1 := project.CanonicalDirKey(dir1)
		key2 := project.CanonicalDirKey(dir2)

		projects := []project.Project{
			{Path: dir1, Name: "Portal"},
			{Path: dir2, Name: "Portal"},
		}
		sessions := []Session{
			{Name: "s1", Dir: dir1},
			{Name: "s2", Dir: dir2},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		rows := sessionRows(items)
		if len(rows) != 2 {
			t.Fatalf("len(rows) = %d, want 2", len(rows))
		}
		keys := map[string]bool{}
		for _, si := range rows {
			if si.GroupHeading != "Portal" {
				t.Errorf("GroupHeading = %q, want %q", si.GroupHeading, "Portal")
			}
			keys[si.GroupKey] = true
		}
		if !keys[key1] || !keys[key2] {
			t.Errorf("expected two distinct group keys %q and %q, got %v", key1, key2, keys)
		}
		if len(keys) != 2 {
			t.Errorf("len(distinct keys) = %d, want 2", len(keys))
		}

		headers := headerRows(items)
		if len(headers) != 2 {
			t.Errorf("len(headers) = %d, want 2 (one per distinct-dir group)", len(headers))
		}
		for _, h := range headers {
			if h.Heading != "Portal" {
				t.Errorf("header heading = %q, want %q", h.Heading, "Portal")
			}
		}
	})

	t.Run("routes a session with empty Dir to the Unknown bucket", func(t *testing.T) {
		sessions := []Session{{Name: "no-dir"}}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{}), nil)

		rows := sessionRows(items)
		if len(rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(rows))
		}
		si := rows[0]
		if !si.CatchAll {
			t.Errorf("CatchAll = false, want true")
		}
		if si.GroupHeading != "Unknown" {
			t.Errorf("GroupHeading = %q, want %q", si.GroupHeading, "Unknown")
		}
		if si.Session.Name != "no-dir" {
			t.Errorf("Session.Name = %q, want %q", si.Session.Name, "no-dir")
		}
	})

	t.Run("routes a stamped dir with no matching project record to the Unknown bucket", func(t *testing.T) {
		dir := t.TempDir()
		sessions := []Session{{Name: "orphan", Dir: dir}}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{}), nil)

		rows := sessionRows(items)
		if len(rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(rows))
		}
		si := rows[0]
		if !si.CatchAll {
			t.Errorf("CatchAll = false, want true")
		}
		if si.GroupHeading != "Unknown" {
			t.Errorf("GroupHeading = %q, want %q", si.GroupHeading, "Unknown")
		}
	})

	t.Run("appends Unknown items after known-project items", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Known"}}
		sessions := []Session{
			{Name: "unknown-1"},
			{Name: "known-1", Dir: dir},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		rows := sessionRows(items)
		if len(rows) != 2 {
			t.Fatalf("len(rows) = %d, want 2", len(rows))
		}
		first := rows[0]
		if first.CatchAll {
			t.Errorf("first row is CatchAll, want known-project item first")
		}
		last := rows[1]
		if !last.CatchAll {
			t.Errorf("last row is not CatchAll, want Unknown item last")
		}
	})

	t.Run("returns an empty slice for zero live sessions", func(t *testing.T) {
		items := buildByProject(nil, project.NewIndex(project.Catalog{}), nil)

		if len(items) != 0 {
			t.Fatalf("len(items) = %d, want 0", len(items))
		}
	})

	t.Run("suppresses the Unknown heading when no session is unresolvable", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{
			{Name: "s1", Dir: dir},
			{Name: "s2", Dir: dir},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		for _, si := range sessionRows(items) {
			if si.CatchAll {
				t.Errorf("unexpected catch-all item %+v; Unknown heading should be suppressed", si)
			}
			if si.GroupHeading == unknownHeading {
				t.Errorf("unexpected Unknown heading; should be suppressed when no session is unresolvable")
			}
		}
		for _, h := range headerRows(items) {
			if h.Heading == unknownHeading {
				t.Errorf("unexpected Unknown header; should be suppressed when no session is unresolvable")
			}
		}
	})

	t.Run("orders Unknown catch-all items by session name", func(t *testing.T) {
		sessions := []Session{
			{Name: "charlie"},
			{Name: "alpha"},
			{Name: "bravo"},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{}), nil)

		rows := sessionRows(items)
		if len(rows) != 3 {
			t.Fatalf("len(rows) = %d, want 3", len(rows))
		}
		wantNames := []string{"alpha", "bravo", "charlie"}
		for i, want := range wantNames {
			si := rows[i]
			if si.Session.Name != want {
				t.Errorf("row[%d].Session.Name = %q, want %q", i, si.Session.Name, want)
			}
		}
	})

	t.Run("stamps each Unknown catch-all item GroupKey with the heading constant", func(t *testing.T) {
		sessions := []Session{{Name: "no-dir"}}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{}), nil)

		rows := sessionRows(items)
		if len(rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(rows))
		}
		si := rows[0]
		if si.GroupKey != unknownHeading {
			t.Errorf("GroupKey = %q, want %q", si.GroupKey, unknownHeading)
		}
	})

	t.Run("pins the Unknown catch-all group last after alphabetical project headings", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Zulu"}}
		sessions := []Session{
			{Name: "orphan"},
			{Name: "zulu-1", Dir: dir},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		rows := sessionRows(items)
		if len(rows) != 2 {
			t.Fatalf("len(rows) = %d, want 2", len(rows))
		}
		first := rows[0]
		if first.GroupHeading != "Zulu" {
			t.Errorf("first row heading = %q, want %q", first.GroupHeading, "Zulu")
		}
		last := rows[1]
		if !last.CatchAll || last.GroupHeading != unknownHeading {
			t.Errorf("last row = %+v, want Unknown catch-all pinned last", last)
		}

		headers := headerRows(items)
		if len(headers) != 2 {
			t.Fatalf("len(headers) = %d, want 2", len(headers))
		}
		if headers[0].Heading != "Zulu" {
			t.Errorf("first header heading = %q, want %q", headers[0].Heading, "Zulu")
		}
		if headers[1].Heading != unknownHeading {
			t.Errorf("last header heading = %q, want %q (Unknown pinned last)", headers[1].Heading, unknownHeading)
		}
	})

	t.Run("never drops a session: every input session appears exactly once", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{
			{Name: "resolved", Dir: dir},
			{Name: "unresolvable-dir"},
			{Name: "deleted-project", Dir: t.TempDir()},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		counts := map[string]int{}
		for _, si := range sessionRows(items) {
			counts[si.Session.Name]++
		}
		for _, s := range sessions {
			if counts[s.Name] != 1 {
				t.Errorf("session %q appears %d times, want exactly 1", s.Name, counts[s.Name])
			}
		}
	})

	t.Run("routes both an unresolvable-dir and a deleted-project session to Unknown", func(t *testing.T) {
		dir := t.TempDir()
		projects := []project.Project{{Path: dir, Name: "Portal"}}
		sessions := []Session{
			{Name: "unresolvable-dir"},
			{Name: "deleted-project", Dir: t.TempDir()},
		}

		items := buildByProject(sessions, project.NewIndex(project.Catalog{Projects: projects}), nil)

		rows := sessionRows(items)
		if len(rows) != 2 {
			t.Fatalf("len(rows) = %d, want 2", len(rows))
		}
		for _, si := range rows {
			if !si.CatchAll || si.GroupHeading != unknownHeading {
				t.Errorf("session %q not routed to Unknown: %+v", si.Session.Name, si)
			}
		}
		headers := headerRows(items)
		if len(headers) != 1 {
			t.Fatalf("len(headers) = %d, want 1", len(headers))
		}
		if headers[0].Heading != unknownHeading || headers[0].Count != 2 {
			t.Errorf("header = (%q, %d), want (%q, 2)", headers[0].Heading, headers[0].Count, unknownHeading)
		}
	})
}

func TestBuildByGroup(t *testing.T) {
	const base = "/code"
	catalog := project.Catalog{
		Projects: []project.Project{
			{Path: base + "/harbour/api", Name: "api"},
			{Path: base + "/harbour/web", Name: "web", Group: "Zeta"},
			{Path: base + "/lumen", Name: "lumen"},
			{Path: base + "/quill", Name: "quill", Group: "alpha"},
		},
		Groups: []project.Group{{Name: "Harbour", Folders: []string{base + "/harbour"}}, {Name: "Zeta"}, {Name: "alpha"}},
	}
	in := func(name, dir string) Session { return Session{Name: name, Dir: base + "/" + dir} }

	tests := []struct {
		name     string
		sessions []Session
		want     []string
	}{
		{name: "no sessions"},
		{
			name:     "headings by name whatever its case, sessions by name, No group last",
			sessions: []Session{in("s-lumen", "lumen"), in("s-web", "harbour/web"), in("s-api-2", "harbour/api"), in("s-quill", "quill"), in("s-api-1", "harbour/api")},
			want:     []string{"alpha (1)", "s-quill", "Harbour (2)", "s-api-1", "s-api-2", "Zeta (1)", "s-web", "No group (1)", "s-lumen"},
		},
		{
			name:     "every session in a group shows no No group",
			sessions: []Session{in("s-quill", "quill")},
			want:     []string{"alpha (1)", "s-quill"},
		},
		{
			name:     "a session of no remembered project comes by the folders above it",
			sessions: []Session{in("s-new", "harbour/new"), in("s-old", "gone")},
			want:     []string{"Harbour (1)", "s-new", "No group (1)", "s-old"},
		},
		{
			name:     "a session with no folder is in no group",
			sessions: []Session{{Name: "charlie"}, {Name: "alpha"}, {Name: "bravo"}},
			want:     []string{"No group (3)", "alpha", "bravo", "charlie"},
		},
		{
			name: "a session comes by its recorded project, not the folder it was made in",
			sessions: []Session{
				{Name: "s-worktree", Dir: "/tmp/worktrees/api-fix", Project: base + "/harbour/api"},
				{Name: "s-elsewhere", Dir: base + "/quill", Project: base + "/lumen"},
			},
			want: []string{"Harbour (1)", "s-worktree", "No group (1)", "s-elsewhere"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := func(dir string) string { return dir }
			items := buildByGroup(tt.sessions, project.NewIndexBy(catalog, key), nil)
			var got []string
			for _, it := range items {
				switch v := it.(type) {
				case HeaderItem:
					got = append(got, fmt.Sprintf("%s (%d)", v.Heading, v.Count))
				case SessionItem:
					got = append(got, v.Session.Name)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("rows = %q, want %q", got, tt.want)
			}
		})
	}
}

// The project is the one recorded as the session was made, whatever becomes of
// the folder it was made in, or of the project in the list of those remembered.
func TestBuildByProject_GroupsByTheRecordedProject(t *testing.T) {
	key := func(dir string) string { return dir }
	idx := project.NewIndexBy(project.Catalog{Projects: []project.Project{
		{Path: "/code/api", Name: "Billing"},
		{Path: "/code/web", Name: "web"},
	}}, key)
	for _, tt := range []struct {
		name    string
		session Session
		want    string
	}{
		{"a worktree's session is under its repository", Session{Dir: "/trees/api-fix", Project: "/code/api"}, "Billing"},
		{"over the folder it was made in", Session{Dir: "/code/web", Project: "/code/api"}, "Billing"},
		{"with none recorded, the folder it was made in", Session{Dir: "/code/web"}, "web"},
		{"one no longer remembered goes by its folder's name", Session{Dir: "/trees/x", Project: "/code/gone.git"}, "gone"},
		{"a folder never remembered is unknown", Session{Dir: "/code/other"}, unknownHeading},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := sessionRows(buildByProject([]Session{tt.session}, idx, nil))
			if len(rows) != 1 || rows[0].GroupHeading != tt.want {
				t.Errorf("rows = %+v, want the session under %q", rows, tt.want)
			}
		})
	}
}
