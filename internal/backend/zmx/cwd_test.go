package zmx

import (
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/printable"
)

func TestOSC7ReadsBackAsItsDirectory(t *testing.T) {
	for _, dir := range []string{"/", "/srv/app", "/srv/a dir·x", "/tmp/100%", "/srv/a;b#c?d", "/srv/tab\there", "/srv/\x1b\\x", "/srv/a:b@c~d", "//srv"} {
		t.Run(dir, func(t *testing.T) {
			uri, ok := oscURI(osc7("leos-mac.local", dir))
			if !ok {
				t.Fatalf("osc7(%q) = %q, want one OSC 7 with no control byte inside", dir, osc7("leos-mac.local", dir))
			}
			if got, want := localDir(uri, "leos-mac.local"), shown(dir); got != want {
				t.Errorf("localDir(osc7(%q)) = %q, want %q", dir, got, want)
			}
		})
	}
}

func FuzzOSC7ReadsBackAsItsDirectory(f *testing.F) {
	f.Add("srv/a dir·x/100%")
	f.Fuzz(func(t *testing.T, path string) {
		dir := "/" + path
		uri, ok := oscURI(osc7("host", dir))
		if !ok {
			t.Fatalf("osc7(%q) = %q, want one OSC 7 with no control byte inside", dir, osc7("host", dir))
		}
		if got, want := localDir(uri, "host"), shown(dir); got != want {
			t.Errorf("localDir(osc7(%q)) = %q, want %q", dir, got, want)
		}
	})
}

// shown is dir as localDir gives it: none for one that would act on what shows it.
func shown(dir string) string {
	if !printable.Text(dir) {
		return ""
	}
	return dir
}

// oscURI is the URI an OSC 7 carries, and whether osc is one OSC 7 whose URI
// holds no control byte to end it early.
func oscURI(osc []byte) (string, bool) {
	uri, opened := strings.CutPrefix(string(osc), "\x1b]7;")
	uri, closed := strings.CutSuffix(uri, "\x1b\\")
	return uri, opened && closed && !strings.ContainsFunc(uri, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func TestLocalDir(t *testing.T) {
	const host = "leos-mac.local"
	for _, tt := range []struct {
		name string
		cwd  string
		want string
	}{
		{"a plain path", "/srv/app", "/srv/app"},
		{"a file URI on this host, as zmx writes it", "file://leos-mac.local/srv/my%20app", "/srv/my app"},
		{"a file URI with no host", "file:///srv/app", "/srv/app"},
		{"a file URI on localhost", "file://localhost/srv/app", "/srv/app"},
		{"the host's short name where gethostname gives the full one", "file://leos-mac/srv/app", "/srv/app"},
		{"the host's name in another case", "file://LEOS-MAC.LOCAL/srv/app", "/srv/app"},
		{"the host's full name under another domain", "file://leos-mac.lan/srv/app", "/srv/app"},
		{"kitty's scheme", "kitty-shell-cwd://leos-mac.local/srv/app", "/srv/app"},
		{"a percent-encoded percent", "file://leos-mac.local/tmp/100%25", "/tmp/100%"},
		{"another host", "file://build-box/srv/app", ""},
		{"another host sharing a prefix", "file://leos-mac-2.local/srv/app", ""},
		{"an unsupported scheme", "http://leos-mac.local/srv/app", ""},
		{"a URI with no path", "file://leos-mac.local", ""},
		{"a relative path", "srv/app", ""},
		{"nothing", "", ""},
		{"an encoded escape, which would act on a terminal shown it", "file:///srv/%1B%5B2Japp", ""},
		{"an encoded newline", "file:///srv/a%0Ab", ""},
		{"an encoded control past ASCII", "file:///srv/a%C2%9Bb", ""},
		{"an encoded bidi override, which would disguise it", "file:///srv/a%E2%80%AEb", ""},
		{"bytes that are no text", "file:///srv/a%FFb", ""},
		{"a plain path holding an escape", "/srv/a\x1b[2Jb", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := localDir(tt.cwd, host); got != tt.want {
				t.Errorf("localDir(%q, %q) = %q, want %q", tt.cwd, host, got, tt.want)
			}
		})
	}

	t.Run("it takes only a host-less or localhost cwd as local when the hostname is unknown", func(t *testing.T) {
		for cwd, want := range map[string]string{
			"file:///srv/app":          "/srv/app",
			"file://localhost/srv/app": "/srv/app",
			"file://leos-mac/srv/app":  "",
		} {
			if got := localDir(cwd, ""); got != want {
				t.Errorf("localDir(%q, \"\") = %q, want %q", cwd, got, want)
			}
		}
	})
}
