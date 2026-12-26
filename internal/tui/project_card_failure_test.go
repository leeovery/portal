package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/alias"
)

var errDisk = errors.New("no space left on device")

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
		// unsaved is an edit refused before anything is asked to save it.
		unsaved bool
	}
	for name, tt := range map[string]edit{
		"a rename": {
			editor: smProjectEditor{renameErr: errDisk}, field: editFieldName, keys: []tea.KeyPressMsg{enter, press('x'), enter},
			want: "couldn't rename proj: no space left on device", wantAliases: []string{"a"},
		},
		"an alias naming another directory": {
			aliases: smAliasEditor{aliases: map[string]string{"b": "/home/user/code/web"}}, field: editFieldAliases, cursor: 1, keys: []tea.KeyPressMsg{enter, press('b'), enter},
			want: "alias b already names ~/code/web", wantAliases: []string{"a"}, unsaved: true,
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
			m.home = "/home/user"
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
			if tt.unsaved && len(tt.aliases.setCalls) != 0 {
				t.Errorf("it saved %+v, want nothing", tt.aliases.setCalls)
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
	one := oneProjectLoaded()
	m = ingestLanding(t, resizedTo(t, m, 100, 40), []Session{{Name: "alpha", Project: one[0].Path}}, one)
	m, _ = pressKeys(m, press('e'))
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "couldn't read the aliases: no space left on device") {
		t.Errorf("the modal doesn't say why it shows no aliases:\n%s", view)
	}
}
