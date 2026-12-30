package cmd

import (
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/themetest"
)

func TestDoctorAgents(t *testing.T) {
	const secret = "s3cret-token"
	usable := `{"name":"` + secret + `","run":"` + secret + `"}`
	for name, tt := range map[string]struct {
		content, want string
		status        checkStatus
	}{
		"no config.json":    {"", "none listed", checkInfo},
		"no agents":         {`{"theme":"nord"}`, "none listed", checkInfo},
		"an empty list":     {`{"agents":[]}`, "none listed", checkInfo},
		"all usable":        {`{"agents":[` + usable + `,` + usable + `]}`, "2 listed", checkPass},
		"some left out":     {`{"agents":[` + usable + `,{"name":"` + secret + `"},{"run":"` + secret + `"},"` + secret + `"]}`, "entry 2 has no usable run, so it is left out; entry 3 has no usable name, so it is left out; entry 4 is not an object, so it is left out", checkInfo},
		"no list":           {`{"agents":` + usable + `}`, "the setting is not a list, so there are none", checkInfo},
		"not JSON":          {`{"agents":[` + usable, "config.json is not valid JSON; no agents are read", checkInfo},
		"not a JSON object": {`[` + usable + `]`, "config.json is not a JSON object; no agents are read", checkInfo},
	} {
		t.Run(name, func(t *testing.T) {
			setConfigFile(t, tt.content)
			out, _, err := runDoctorWith(t, healthyDoctorDeps(t))
			if err != nil {
				t.Errorf("Execute err = %v, want nil: the agents never fail doctor", err)
			}
			if want := "  " + checkMarker(tt.status) + " agents: " + tt.want; !strings.Contains(out.String(), "\n"+want+"\n") {
				t.Errorf("the report has no line %q:\n%s", want, out)
			}
			if strings.Contains(out.String(), secret) {
				t.Errorf("the report quotes an agent:\n%s", out)
			}
		})
	}
}

func TestDoctorAgentsStandDownWhenConfigCannotBeRead(t *testing.T) {
	path := setConfigFile(t, `{"agents":[]}`)
	if err := themetest.DenyRead(t, path); err == nil {
		t.Skip("config.json stayed readable at mode 0000 (running as root?)")
	}
	for name, store := range map[string]*config.Store{"no store": nil, "unreadable file": config.NewStore(path)} {
		want := checkResult{name: "agents", status: checkNotEvaluable, detail: configReadStandDownPhrase}
		if got := checkAgents(store); got != want {
			t.Errorf("%s: checkAgents = %+v; want %+v", name, got, want)
		}
	}
}
