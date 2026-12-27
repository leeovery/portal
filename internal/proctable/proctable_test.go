package proctable

import (
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

// procArgsOf builds a kern.procargs2 buffer as the kernel lays one out.
func procArgsOf(path string, argv, env []string) []byte {
	b := binary.NativeEndian.AppendUint32(nil, uint32(len(argv)))
	b = append(b, path...)
	b = append(b, make([]byte, pathAlign-len(path)%pathAlign)...)
	for _, s := range append(slices.Clone(argv), env...) {
		b = append(append(b, s...), 0)
	}
	return append(b, 0, 'p', 't', 'r', '_', 'm', 'u', 'n', 'g', 'e', '=', 0)
}

func TestParseArgs(t *testing.T) {
	t.Run("it reads argv and the environment, and stops at the end of the environment", func(t *testing.T) {
		argv := []string{"/opt/zmx", "attach", "has space", ""}
		env := []string{"ZMX_DIR=/tmp/zx-1", "HOME=/h", "EMPTY="}

		got, err := parseArgs(procArgsOf("/opt/zmx", argv, env))

		if err != nil || !slices.Equal(got.Argv, argv) || !slices.Equal(got.Env, env) {
			t.Errorf("parseArgs = %+v, %v; want argv %q, env %q", got, err, argv, env)
		}
	})

	t.Run("it reads the executable path and an empty argv[0], whatever the executable path's length", func(t *testing.T) {
		for _, path := range []string{"/opt/zmx", "/opt/zmx1", "/opt/zm"} {
			argv := []string{"", "attach", "dev"}

			got, err := parseArgs(procArgsOf(path, argv, nil))

			if err != nil || got.Path != path || !slices.Equal(got.Argv, argv) {
				t.Errorf("parseArgs(path %q) = %+v, %v; want the path, and argv %q", path, got, err, argv)
			}
		}
	})

	t.Run("it refuses a buffer cut short or with a bad count", func(t *testing.T) {
		whole := procArgsOf("/opt/zmx", []string{"zmx", "attach"}, nil)
		negative := binary.NativeEndian.AppendUint32(nil, 0xffffffff)
		for name, raw := range map[string][]byte{
			"empty":                  nil,
			"no executable path end": []byte{1, 0, 0, 0, '/', 'z'},
			"arguments cut short":    whole[:len(whole)-20],
			"negative count":         append(negative, "/x\x00a\x00"...),
			"padding cut short":      []byte{1, 0, 0, 0, '/', 'z', 0, 0},
			"argument in padding":    []byte{1, 0, 0, 0, '/', 'z', 0, 'a', 0, 0, 0, 0, 'b', 0},
		} {
			t.Run(name, func(t *testing.T) {
				if got, err := parseArgs(raw); !errors.Is(err, errMalformed) {
					t.Errorf("parseArgs(%q) = %+v, %v; want errMalformed", raw, got, err)
				}
			})
		}
	})
}

func FuzzParseArgs(f *testing.F) {
	f.Add(procArgsOf("/opt/zmx", []string{"zmx", "attach", "x"}, []string{"ZMX_DIR=/tmp/zx-1"}))
	f.Fuzz(func(t *testing.T, raw []byte) {
		got, err := parseArgs(raw)
		if err == nil && slices.ContainsFunc(got.Env, func(kv string) bool { return kv == "" }) {
			t.Errorf("parseArgs(%q) returned an empty environment entry", raw)
		}
	})
}

func TestShellTellsAShellByTheNameTheKernelKeeps(t *testing.T) {
	for command, want := range map[string]bool{"zsh": true, "bash": true, "sh": true, "fish": true, "nu": true, "pwsh": true, "elvish": true, "-zsh": false, "zmx": false, "agent": false, "": false} {
		if got := (Process{Command: command}).Shell(); got != want {
			t.Errorf("Shell of %q = %v, want %v", command, got, want)
		}
	}
}

func TestTableHavingTerminal(t *testing.T) {
	const shell, waits, inner, job, stopped, gone = 100, 101, 102, 103, 104, 105
	on := func(pid, parent, group int) Process {
		return Process{PID: pid, PPID: parent, Group: group, Terminal: true, ForegroundGroup: job}
	}
	exited := on(gone, stopped, job)
	exited.Gone = true
	table := TableOf([]Process{on(shell, 1, shell), on(waits, shell, waits), on(inner, waits, inner), on(job, inner, job), on(stopped, shell, stopped), exited})

	having := table.HavingTerminal(table[shell])
	for pid, want := range map[int]bool{shell: true, waits: true, inner: true, job: true, stopped: false, gone: false} {
		if having[pid] != want {
			t.Errorf("%d has the terminal = %v, want %v: in its foreground, or an ancestor of what is", pid, having[pid], want)
		}
	}
	if off := (Process{PID: job, Group: job, ForegroundGroup: job}); len(table.HavingTerminal(off)) != 0 {
		t.Error("something has the terminal of a process on none")
	}
}
