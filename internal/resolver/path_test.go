package resolver_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/resolver"
)

func TestIsPathArgument(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		want bool
	}{
		{
			name: "true for paths with /",
			arg:  "foo/bar",
			want: true,
		},
		{
			name: "true for absolute path with leading /",
			arg:  "/usr/local",
			want: true,
		},
		{
			name: "true for paths starting with .",
			arg:  ".",
			want: true,
		},
		{
			name: "true for relative path starting with ./",
			arg:  "./subdir",
			want: true,
		},
		{
			name: "true for parent directory ..",
			arg:  "..",
			want: true,
		},
		{
			name: "true for paths starting with ~",
			arg:  "~/Code",
			want: true,
		},
		{
			name: "true for tilde alone",
			arg:  "~",
			want: true,
		},
		{
			name: "false for plain words",
			arg:  "myproject",
			want: false,
		},
		{
			name: "false for empty string",
			arg:  "",
			want: false,
		},
		{
			name: "false for the search-form shape",
			arg:  "/port",
			want: false,
		},
		{
			name: "true for a multi-segment absolute path",
			arg:  "/Users/lucygray/Code/portal",
			want: true,
		},
		{
			name: "true for a single segment carrying a trailing slash",
			arg:  "/tmp/",
			want: true,
		},
		{
			name: "false for a bare slash",
			arg:  "/",
			want: false,
		},
		{
			name: "true for ./port",
			arg:  "./port",
			want: true,
		},
		{
			name: "true for ~/port",
			arg:  "~/port",
			want: true,
		},
		{
			name: "false for a bare word",
			arg:  "port",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolver.IsPathArgument(tt.arg)
			if got != tt.want {
				t.Errorf("IsPathArgument(%q) = %v, want %v", tt.arg, got, tt.want)
			}
		})
	}
}

func TestIsSearchSigil(t *testing.T) {
	// The recognition is a pure test of the argument's shape, so every case below
	// holds whether or not the named directory exists on this machine.
	tests := []struct {
		name string
		arg  string
		want bool
	}{
		{
			name: "it recognises a single-segment leading-slash argument as a search form",
			arg:  "/port",
			want: true,
		},
		{
			name: "it recognises a bare slash as a search form",
			arg:  "/",
			want: true,
		},
		{
			name: "it rejects a multi-segment absolute path",
			arg:  "/Users/lucygray/Code/portal",
			want: false,
		},
		{
			name: "it rejects a single segment carrying a trailing slash",
			arg:  "/tmp/",
			want: false,
		},
		{
			name: "it rejects a dot-relative path",
			arg:  "./port",
			want: false,
		},
		{
			name: "it rejects a tilde path",
			arg:  "~/port",
			want: false,
		},
		{
			name: "it rejects a bare word",
			arg:  "port",
			want: false,
		},
		{
			name: "it rejects the empty string",
			arg:  "",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolver.IsSearchSigil(tt.arg); got != tt.want {
				t.Errorf("IsSearchSigil(%q) = %v, want %v", tt.arg, got, tt.want)
			}
		})
	}
}

func TestSearchTerm(t *testing.T) {
	t.Run("it returns the term after the slash", func(t *testing.T) {
		if got := resolver.SearchTerm("/port"); got != "port" {
			t.Errorf("SearchTerm(%q) = %q, want %q", "/port", got, "port")
		}
	})

	t.Run("it returns an empty term for a bare slash", func(t *testing.T) {
		for _, bare := range []string{"/", "/  "} {
			if got := resolver.SearchTerm(bare); got != "" {
				t.Errorf("SearchTerm(%q) = %q, want an empty term", bare, got)
			}
		}
	})
}

func TestResolvePath(t *testing.T) {
	t.Run("resolves relative path to absolute", func(t *testing.T) {
		dir := t.TempDir()
		dir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatalf("failed to eval symlinks: %v", err)
		}
		subDir := filepath.Join(dir, "sub")
		if err := os.Mkdir(subDir, 0o755); err != nil {
			t.Fatalf("failed to create subdir: %v", err)
		}

		t.Chdir(dir)

		got, err := resolver.ResolvePath("sub")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !filepath.IsAbs(got) {
			t.Errorf("expected absolute path, got %q", got)
		}
		if got != subDir {
			t.Errorf("ResolvePath(\"sub\") = %q, want %q", got, subDir)
		}
	})

	t.Run("expands tilde to home directory", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("failed to get home dir: %v", err)
		}

		got, err := resolver.ResolvePath("~")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got != home {
			t.Errorf("ResolvePath(\"~\") = %q, want %q", got, home)
		}
	})

	t.Run("expands tilde with subpath", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("failed to get home dir: %v", err)
		}

		got, err := resolver.ResolvePath("~/")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got != home {
			t.Errorf("ResolvePath(\"~/\") = %q, want %q", got, home)
		}
	})

	t.Run("returns error for non-existent path", func(t *testing.T) {
		_, err := resolver.ResolvePath("/nonexistent/path/that/does/not/exist")
		if err == nil {
			t.Fatal("expected error, got nil")
		}

		want := "Directory not found: /nonexistent/path/that/does/not/exist"
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("returns error when path is a file", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "file.txt")
		if err := os.WriteFile(filePath, []byte("content"), 0o644); err != nil {
			t.Fatalf("failed to create file: %v", err)
		}

		_, err := resolver.ResolvePath(filePath)
		if err == nil {
			t.Fatal("expected error, got nil")
		}

		want := "not a directory: " + filePath
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("resolves dot to current working directory", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get cwd: %v", err)
		}

		got, err := resolver.ResolvePath(".")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got != cwd {
			t.Errorf("ResolvePath(\".\") = %q, want %q", got, cwd)
		}
	})

	t.Run("resolves absolute path as-is", func(t *testing.T) {
		dir := t.TempDir()

		got, err := resolver.ResolvePath(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got != dir {
			t.Errorf("ResolvePath(%q) = %q, want %q", dir, got, dir)
		}
	})
}

func TestNormalisePath(t *testing.T) {
	t.Run("returns absolute path unchanged", func(t *testing.T) {
		got := resolver.NormalisePath("/Users/leo/Code/mod2/api")
		if got != "/Users/leo/Code/mod2/api" {
			t.Errorf("NormalisePath(%q) = %q, want %q", "/Users/leo/Code/mod2/api", got, "/Users/leo/Code/mod2/api")
		}
	})

	t.Run("expands tilde to home directory", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("failed to get home dir: %v", err)
		}

		got := resolver.NormalisePath("~/Code/mod2/api")
		want := filepath.Join(home, "Code/mod2/api")
		if got != want {
			t.Errorf("NormalisePath(%q) = %q, want %q", "~/Code/mod2/api", got, want)
		}
	})

	t.Run("expands bare tilde to home directory", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("failed to get home dir: %v", err)
		}

		got := resolver.NormalisePath("~")
		if got != home {
			t.Errorf("NormalisePath(%q) = %q, want %q", "~", got, home)
		}
	})

	t.Run("resolves relative path to absolute", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get cwd: %v", err)
		}

		got := resolver.NormalisePath("subdir/project")
		want := filepath.Join(cwd, "subdir/project")
		if got != want {
			t.Errorf("NormalisePath(%q) = %q, want %q", "subdir/project", got, want)
		}
	})

	t.Run("resolves dot-relative path to absolute", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get cwd: %v", err)
		}

		got := resolver.NormalisePath("./myproject")
		want := filepath.Join(cwd, "myproject")
		if got != want {
			t.Errorf("NormalisePath(%q) = %q, want %q", "./myproject", got, want)
		}
	})

	t.Run("always returns absolute path", func(t *testing.T) {
		got := resolver.NormalisePath("relative")
		if !filepath.IsAbs(got) {
			t.Errorf("NormalisePath(%q) = %q, expected absolute path", "relative", got)
		}
	})
}

// The abbreviation is a pure string test, so every case holds without touching
// the disk.
func TestAbbreviateHome(t *testing.T) {
	tests := []struct {
		name, home, path, want string
	}{
		{name: "a path under the home", home: "/home/user", path: "/home/user/code/portal", want: "~/code/portal"},
		{name: "the home itself", home: "/home/user", path: "/home/user", want: "~"},
		{name: "a home with a trailing slash", home: "/home/user/", path: "/home/user/code/portal", want: "~/code/portal"},
		{name: "a home with a trailing slash, itself", home: "/home/user/", path: "/home/user", want: "~"},
		{name: "a home-prefix lookalike", home: "/home/user", path: "/home/userX/code", want: "/home/userX/code"},
		{name: "an unrelated absolute path", home: "/home/user", path: "/opt/tools", want: "/opt/tools"},
		{name: "a root home, itself", home: "/", path: "/", want: "~"},
		{name: "a root home, a path under it", home: "/", path: "/opt/tools", want: "/opt/tools"},
		{name: "an empty home", home: "", path: "/home/user/code", want: "/home/user/code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolver.AbbreviateHome(tt.home, tt.path); got != tt.want {
				t.Errorf("AbbreviateHome(%q, %q) = %q, want %q", tt.home, tt.path, got, tt.want)
			}
		})
	}
}

func TestAbbreviateHomeReadsNoEnvironment(t *testing.T) {
	t.Setenv("HOME", "/elsewhere")

	if got, want := resolver.AbbreviateHome("/home/user", "/home/user/code"), "~/code"; got != want {
		t.Errorf("AbbreviateHome(/home/user, /home/user/code) under HOME=/elsewhere = %q, want %q", got, want)
	}
}

func TestAbbreviateHomeIsTheInverseOfExpandTilde(t *testing.T) {
	const home = "/home/user"
	t.Setenv("HOME", home)

	if got := resolver.ExpandTilde(resolver.AbbreviateHome(home, home+"/code/portal")); got != home+"/code/portal" {
		t.Errorf("round trip = %q, want %q", got, home+"/code/portal")
	}
}

func TestProcessHome(t *testing.T) {
	t.Run("it is the environment's home", func(t *testing.T) {
		t.Setenv("HOME", "/home/process")
		if got := resolver.ProcessHome(); got != "/home/process" {
			t.Errorf("ProcessHome() = %q, want /home/process", got)
		}
	})

	t.Run("it is empty where the home cannot be resolved", func(t *testing.T) {
		t.Setenv("HOME", "")
		if got := resolver.ProcessHome(); got != "" {
			t.Errorf("ProcessHome() = %q, want empty", got)
		}
	})
}
