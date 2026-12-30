package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/logtest"
)

// A change to the agents is there at the next picker, one opened again after an attach
// among them.
func TestEachPickerReadsTheAgentsAfresh(t *testing.T) {
	fake, rec := stageAttach(t, "api-x7Kd9a")
	rec.answer(outcome(attachkeys.Detach), outcome(attachkeys.Detach))
	card := []pickerStep{rested, typed('n')}
	pickers := stageRealPickers(t, fake, append(slices.Clone(card), typedCode(tea.KeyEscape), typedCode(tea.KeyEnter)), card)
	list := func(name string) {
		if err := os.WriteFile(os.Getenv("PORTAL_CONFIG_FILE"), []byte(`{"theme":"nord","agents":[{"name":"`+name+`","run":"true"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"scribe", "mason"}
	list(names[0])
	pickers.landed = func() { list(names[1]) }

	if err := openSession(contextCommand(), "api-x7Kd9a"); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	if len(pickers.opened) != len(names) {
		t.Fatalf("%d pickers opened, want %d", len(pickers.opened), len(names))
	}
	for i, name := range names {
		if shown := pickers.shown[i][0]; !strings.Contains(shown, "^o start "+name) {
			t.Errorf("picker %d's card doesn't offer to start %s:\n%s", i, name, shown)
		}
	}
}

// Each entry left out is warned of, and nothing any entry holds is logged, whatever
// becomes of it.
func TestAgentsLeftOutAreLoggedAndNoneIsQuoted(t *testing.T) {
	const secret = "s3cret-token"
	for name, tt := range map[string]struct {
		config string
		want   []string
	}{
		"left out":  {`{"agents":[{"name":"` + secret + `","run":"` + secret + `"},{"name":"` + secret + `"},7]}`, []string{"entry 2 has no usable run, so it is left out", "entry 3 is not an object, so it is left out"}},
		"no list":   {`{"agents":"` + secret + `"}`, []string{"the setting is not a list, so there are none"}},
		"cut short": {`{"agents":["` + secret, []string{"not valid JSON"}},
		"unquoted":  {`{"agents":[{"name":"a","run":` + secret + `}]}`, []string{"not valid JSON"}},
		"no object": {`["` + secret + `"]`, []string{"not a JSON object"}},
		"all right": {`{"agents":[{"name":"` + secret + `","run":"` + secret + `"}]}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			sink := logtest.Install(t)
			fake, _ := stageAttach(t, "api-x7Kd9a")
			stageRealPickers(t, fake, []pickerStep{typed('q')})
			setConfigFile(t, tt.config)

			if _, err := reopenPicker(contextCommand(), fake, pickerLanding{}); err != nil {
				t.Fatalf("the picker: %v", err)
			}
			records := sink.Records().Matching("sessions", "agent config")
			if len(records) != len(tt.want) {
				t.Fatalf("%d records, want %d: %+v", len(records), len(tt.want), records)
			}
			for i, r := range records {
				if r.Level != slog.LevelWarn {
					t.Errorf("record %d is at %v, want WARN", i, r.Level)
				}
				if strings.HasPrefix(tt.want[i], "not ") {
					if got, want := r.AttrString(t, "error"), "config: "+os.Getenv("PORTAL_CONFIG_FILE")+" is "+tt.want[i]; got != want {
						t.Errorf("record %d says %q, want %q, and nothing the decoder says", i, got, want)
					}
				} else if got := r.AttrString(t, "detail"); got != tt.want[i] {
					t.Errorf("record %d says %q, want %q", i, got, tt.want[i])
				}
			}
			for _, r := range sink.Records() {
				if line := fmt.Sprintf("%+v", r); strings.Contains(line, secret) {
					t.Errorf("the log quotes an agent: %s", line)
				}
			}
		})
	}
}

// What an agent runs is nobody's to read in the log of the session it starts, nor in why
// it couldn't.
func TestAnAgentStartedIsNotQuotedInTheLog(t *testing.T) {
	const run = `true "s3cret-token"`
	for name, fails := range map[string]error{"started": nil, "refused": errors.New("zmx refused")} {
		t.Run(name, func(t *testing.T) {
			sink := logtest.Install(t)
			fake, _ := stageAttach(t, "api-x7Kd9a")
			fake.Fail(backendtest.OpCreate, fails)
			stageRealPickers(t, fake, []pickerStep{typed('n'), {key: tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}, lands: true}})
			t.Chdir(t.TempDir())
			withFuncSeam(t, &bootstrapExe, func() (string, error) { return keptExe, nil })
			listed, err := json.Marshal(map[string]any{"theme": "nord", "agents": []map[string]string{{"name": "scribe", "run": run}}})
			if err != nil {
				t.Fatal(err)
			}
			setConfigFile(t, string(listed))

			_, stderr, err := runRootCmd(t, "open")

			made := fake.CallsTo(backendtest.OpCreate)
			if len(made) != 1 {
				t.Fatalf("it made %d sessions, want one", len(made))
			}
			if strings.Contains(stderr.String()+fmt.Sprint(err), "s3cret") {
				t.Errorf("open = %v, saying %q, want nothing of what it runs", err, stderr)
			}
			for _, r := range sink.Records() {
				if line := fmt.Sprintf("%+v", r); strings.Contains(line, "s3cret") {
					t.Errorf("the log quotes what it runs: %s", line)
				}
			}
		})
	}
}
