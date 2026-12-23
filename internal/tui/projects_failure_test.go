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

func (s refusingProjects) List() ([]project.Project, error)       { return s.projects, s.listErr }
func (s refusingProjects) CleanStale() ([]project.Project, error) { return nil, nil }
func (s refusingProjects) Remove(string, string) error            { return errDisk }

var errDisk = errors.New("no space left on device")

func TestProjectsPage_AFailedDeleteFlashesAndKeepsTheRows(t *testing.T) {
	projects := []project.Project{{Path: "/code/api", Name: "api"}, {Path: "/code/web", Name: "web"}}
	open := func(t *testing.T, store ProjectStore) Model {
		t.Helper()
		m := resizedTo(t, New(fakeLister{}, WithProjectStore(store)), 100, 30)
		return ingestLanding(t, m, nil, projects)
	}

	t.Run("the delete's own words", func(t *testing.T) {
		m, cmd := pressKeys(open(t, refusingProjects{projects: projects}), press('d'), press('y'))
		m, _ = land(t, m, cmd)

		view := ansi.Strip(m.View().Content)
		if want := "couldn't delete project api: no space left on device"; !strings.Contains(view, want) {
			t.Errorf("the page lacks %q:\n%s", want, view)
		}
		if got := len(m.projectList.Items()); got != 2 || m.activePage != PageProjects {
			t.Errorf("%d rows on page %v, want both still on the Projects page", got, m.activePage)
		}
	})

	t.Run("over those of a read that then fails too", func(t *testing.T) {
		m, cmd := pressKeys(open(t, refusingProjects{listErr: project.ErrMalformed}), press('d'), press('y'))
		m, _ = land(t, m, cmd)
		if !strings.HasPrefix(m.flashText, "couldn't delete project api") || len(m.projectList.Items()) != 2 {
			t.Errorf("flash %q over %d rows, want the delete's failure over both", m.flashText, len(m.projectList.Items()))
		}
	})
}

func TestEditModal_AnEditNotKeptSaysWhy(t *testing.T) {
	enter, backspace := keyEnter, tea.KeyPressMsg{Code: tea.KeyBackspace}
	type edit struct {
		editor  smProjectEditor
		aliases smAliasEditor
		field   editField
		cursor  int
		keys    []tea.KeyPressMsg
		want    string
		// wantAliases and wantTags are the chips after.
		wantAliases, wantTags []string
	}
	for name, tt := range map[string]edit{
		"a rename": {
			editor: smProjectEditor{renameErr: errDisk}, field: editFieldName, keys: []tea.KeyPressMsg{enter, press('x'), enter},
			want: "couldn't rename the project: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"an alias naming another directory": {
			aliases: smAliasEditor{aliases: map[string]string{"b": "/home/user/code/web"}}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "alias b already names ~/code/web", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"an alias its line can't hold": {
			aliases: smAliasEditor{setErr: alias.ErrUnstorable}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('='), enter},
			want: "couldn't save alias =: an alias is one name=path line", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"an alias with the aliases unread": {
			aliases: smAliasEditor{loadErr: errDisk}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "couldn't save alias b: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"an alias renamed, the old one not removed": {
			aliases: smAliasEditor{deleteErr: errDisk}, field: editFieldAliases, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "couldn't remove alias a: no space left on device", wantAliases: []string{"ab", "a"}, wantTags: []string{"work"},
		},
		"an alias removed": {
			aliases: smAliasEditor{deleteErr: errDisk}, field: editFieldAliases, keys: []tea.KeyPressMsg{press('x')},
			want: "couldn't remove alias a: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"an alias emptied": {
			aliases: smAliasEditor{deleteErr: errDisk}, field: editFieldAliases, keys: []tea.KeyPressMsg{enter, backspace, enter},
			want: "couldn't remove alias a: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"a new tag": {
			editor: smProjectEditor{addErr: errDisk}, field: editFieldTags, cursor: 1, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "couldn't save tag b: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"a tag replaced": {
			editor: smProjectEditor{replaceErr: errDisk}, field: editFieldTags, keys: []tea.KeyPressMsg{enter, press('s'), enter},
			want: "couldn't save tag works: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
		"a tag removed": {
			editor: smProjectEditor{removeErr: errDisk}, field: editFieldTags, keys: []tea.KeyPressMsg{press('x')},
			want: "couldn't remove tag work: no space left on device", wantAliases: []string{"a"}, wantTags: []string{"work"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := smModel(t, &tt.editor, &tt.aliases, []string{"a"}, []string{"work"})
			m.activePage, m.home = PageProjects, "/home/user"
			m.termWidth, m.termHeight = 100, 40
			m.editFocus = tt.field
			m.editAliasCursor, m.editTagCursor = tt.cursor, tt.cursor
			whole := editModalWidth(m)

			m, _ = pressKeys(m, tt.keys...)

			view := strings.Join(strings.Fields(ansi.Strip(m.viewProjectList())), " ")
			if !strings.Contains(view, flashWarningGlyph+" "+tt.want) {
				t.Errorf("the modal lacks %q:\n%s", tt.want, ansi.Strip(m.viewProjectList()))
			}
			if got := editModalWidth(m); got != whole {
				t.Errorf("the modal is %d cells wide, want it kept at %d", got, whole)
			}
			if !slices.Equal(m.editAliases, tt.wantAliases) || !slices.Equal(m.editTags, tt.wantTags) || m.editName != "proj" {
				t.Errorf("name %q, aliases %q, tags %q; want proj, %q, %q", m.editName, m.editAliases, m.editTags, tt.wantAliases, tt.wantTags)
			}
			if m.editMode != editModeNavigate {
				t.Error("still editing, want the field gone back")
			}

			if m, _ = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab}); m.editFault != "" {
				t.Errorf("the next key left %q up", m.editFault)
			}
		})
	}
}

func editModalWidth(m Model) int {
	return ansi.StringWidth(strings.Split(m.renderEditProjectContent(), "\n")[0])
}

func TestEditModal_OpenedOnAliasesItCannotReadSaysSo(t *testing.T) {
	m := New(fakeLister{}, WithProjectStore(stubProjectStore{}), WithProjectEditor(&smProjectEditor{}), WithAliasEditor(&smAliasEditor{loadErr: errDisk}))
	m = ingestLanding(t, resizedTo(t, m, 100, 40), nil, oneProjectLoaded())
	m, _ = pressKeys(m, press('e'))
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "couldn't read the aliases: no space left on device") {
		t.Errorf("the modal doesn't say why it shows no aliases:\n%s", view)
	}
}
