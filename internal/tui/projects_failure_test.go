package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/alias"
	"github.com/leeovery/portal/internal/project"
)

// refusingProjects is a project store whose every write fails.
type refusingProjects struct {
	projects []project.Project
	listErr  error
}

func (s refusingProjects) Load() (project.Catalog, error) {
	return project.Catalog{Projects: s.projects}, s.listErr
}
func (s refusingProjects) CleanStale() ([]project.Project, error) { return nil, nil }
func (s refusingProjects) Remove(string, string) error            { return errDisk }

var errDisk = errors.New("no space left on device")

func TestProjectsPage_AFailedDeleteFlashesAndKeepsTheRows(t *testing.T) {
	projects := []project.Project{{Path: "/code/api", Name: "api"}, {Path: "/code/web", Name: "web"}}
	open := func(t *testing.T, store ProjectStore) Model {
		t.Helper()
		m := resizedTo(t, New(fakeLister{}, WithProjectStore(store)), 100, 30)
		m, _ = pressKeys(ingestLanding(t, m, nil, projects), press('x'))
		return m
	}

	t.Run("the delete's own words", func(t *testing.T) {
		m, cmd := pressKeys(open(t, refusingProjects{projects: projects}), press('d'), press('y'))
		m = settledAll(t, m, cmd)

		view := ansi.Strip(m.View().Content)
		if want := "couldn't remove project api: no space left on device"; !strings.Contains(view, want) {
			t.Errorf("the page lacks %q:\n%s", want, view)
		}
		if got := len(m.projectList.Items()); got != 2 || m.activePage != PageProjects {
			t.Errorf("%d rows on page %v, want both still on the Projects page", got, m.activePage)
		}
	})

	t.Run("over those of a read that then fails too", func(t *testing.T) {
		m, cmd := pressKeys(open(t, refusingProjects{listErr: project.ErrMalformed}), press('d'), press('y'))
		m = settledAll(t, m, cmd)
		if m.flashText != "" || !strings.HasPrefix(m.failures.said(), "couldn't remove project api") || len(m.projectList.Items()) != 2 {
			t.Errorf("flash %q over %d rows, want the delete's failure alone over both", m.flashText, len(m.projectList.Items()))
		}
	})
}

func TestAnEditTheProjectCardDidntKeepSaysWhy(t *testing.T) {
	enter, backspace := keyEnter, tea.KeyPressMsg{Code: tea.KeyBackspace}
	type edit struct {
		editor  smProjectEditor
		aliases smAliasEditor
		field   editField
		cursor  int
		keys    []tea.KeyPressMsg
		want    string
		// wantAliases are the chips after.
		wantAliases []string
	}
	for name, tt := range map[string]edit{
		"a rename": {
			editor: smProjectEditor{renameErr: errDisk}, field: editFieldName, keys: []tea.KeyPressMsg{enter, press('x'), enter},
			want: "couldn't rename proj: no space left on device", wantAliases: []string{"a"},
		},
		"an alias naming another directory": {
			aliases: smAliasEditor{aliases: map[string]string{"b": "/home/user/code/web"}}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "alias b already names ~/code/web", wantAliases: []string{"a"},
		},
		"an alias its line can't hold": {
			aliases: smAliasEditor{setErr: alias.ErrUnstorable}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('='), enter},
			want: "couldn't save alias =: an alias is one name=path line", wantAliases: []string{"a"},
		},
		"an alias with the aliases unread": {
			aliases: smAliasEditor{loadErr: errDisk}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "couldn't save alias b: no space left on device", wantAliases: []string{"a"},
		},
		"an alias renamed, the old one not removed": {
			aliases: smAliasEditor{deleteErr: errDisk}, field: editFieldAliases, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "couldn't remove alias a: no space left on device", wantAliases: []string{"ab", "a"},
		},
		"an alias removed": {
			aliases: smAliasEditor{deleteErr: errDisk}, field: editFieldAliases, keys: []tea.KeyPressMsg{press('x')},
			want: "couldn't remove alias a: no space left on device", wantAliases: []string{"a"},
		},
		"an alias emptied": {
			aliases: smAliasEditor{deleteErr: errDisk}, field: editFieldAliases, keys: []tea.KeyPressMsg{enter, backspace, enter},
			want: "couldn't remove alias a: no space left on device", wantAliases: []string{"a"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := smModel(t, &tt.editor, &tt.aliases, []string{"a"})
			m.activePage, m.home = PageProjects, "/home/user"
			m.termWidth, m.termHeight = 100, 40
			m.edit.focus = tt.field
			m.edit.aliases.at = tt.cursor

			m, cmd := pressKeys(m, tt.keys...)
			m = settledAll(t, m, cmd)

			view := strings.Join(strings.Fields(ansi.Strip(m.viewProjectCard())), " ")
			if !strings.Contains(view, flashWarningGlyph+" "+tt.want) {
				t.Errorf("the modal lacks %q:\n%s", tt.want, ansi.Strip(m.viewProjectCard()))
			}
			if !slices.Equal(m.edit.aliases.values, tt.wantAliases) || m.edit.project.Name != "proj" {
				t.Errorf("name %q, aliases %q; want proj, %q", m.edit.project.Name, m.edit.aliases.values, tt.wantAliases)
			}
			if m.edit.typing.on {
				t.Error("still editing, want the field gone back")
			}

			if m, _ = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab}); m.edit.note.text != "" {
				t.Errorf("the next key left %q up", m.edit.note.text)
			}
		})
	}
}

func TestTheProjectCardOpenedOnAliasesItCannotReadSaysSo(t *testing.T) {
	m := New(fakeLister{}, WithProjectStore(stubProjectStore{}), WithProjectEditor(&smProjectEditor{}), WithAliasEditor(&smAliasEditor{loadErr: errDisk}))
	m = ingestLanding(t, resizedTo(t, m, 100, 40), nil, oneProjectLoaded())
	m, _ = pressKeys(m, press('x'), press('e'))
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "couldn't read the aliases: no space left on device") {
		t.Errorf("the modal doesn't say why it shows no aliases:\n%s", view)
	}
}
