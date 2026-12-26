// Package scratch keeps a Portal that is no release off the real one: such a
// build runs only when every path it would use is scratch. It denies by
// default. What it can't show to be scratch it refuses, an unset variable's
// default among them, so nothing here lists what is real. It reads links and
// directories' identities and nothing else: no config, no lock, no write.
package scratch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/xdg"
)

// RootVar names a directory whose contents are scratch, beside the system's
// temporary directories.
const RootVar = "PORTAL_SCRATCH_DIR"

const zmxDirVar = "ZMX_DIR"

// Variables names what a path is judged by beside the paths themselves:
// RootVar, and TMPDIR, which says where the system's temporary directory is. A
// process handed this one's paths is judged as this one is when it is handed
// these too.
func Variables() []string { return []string{RootVar, "TMPDIR"} }

// Machine is what a build is judged by.
type Machine struct {
	// Environ is the environment Portal resolves its paths from.
	Environ []string
	// Temp is the system's temporary directories.
	Temp []string
	// Home is the account's home directory, whatever $HOME says.
	Home string
}

// Check returns why this process may not run as an unreleased build, or nil
// when every path it would use is scratch.
func Check() error {
	m, err := thisMachine()
	if err != nil {
		return refuse(err)
	}
	return m.Check()
}

func thisMachine() (Machine, error) {
	// LookupId and not Current, which takes $HOME's word for it in a build with
	// no system lookup, where this fails instead.
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return Machine{}, fmt.Errorf("can't tell the account's home directory: %w", err)
	}
	return Machine{Environ: os.Environ(), Temp: []string{os.TempDir(), "/tmp"}, Home: account.HomeDir}, nil
}

// Check returns why a build run with m's environment could reach the real
// Portal, naming the first path that isn't scratch, or nil when none does.
func (m Machine) Check() error {
	places, err := m.places()
	if err != nil {
		return refuse(err)
	}
	bounds, err := m.bounds()
	if err != nil {
		return refuse(err)
	}
	for _, p := range places {
		if err := bounds.judge(p); err != nil {
			return refuse(err)
		}
	}
	return nil
}

func refuse(why error) error {
	return fmt.Errorf("portal: %w. This build isn't a release, so it runs on scratch paths alone: run it with scripts/scratch-portal", why)
}

func (m Machine) lookup(name string) string { return xdg.EnvSlice(m.Environ)(name) }

// places is every path Portal would use: each xdg resolves, and the zmx
// directory.
func (m Machine) places() ([]xdg.Place, error) {
	places, err := xdg.Places(m.lookup)
	if err != nil {
		return nil, err
	}
	return append(places, xdg.Place{Variable: zmxDirVar, Path: zmx.DirFor(m.Environ), Named: m.lookup(zmxDirVar) != ""}), nil
}

// bounds is what a path is judged against.
type bounds struct {
	homePath string
	home     fs.FileInfo
	// roots are the directories whose contents are scratch.
	roots []fs.FileInfo
	// zmxDefaults are where zmx keeps the sessions of an environment with no
	// ZMX_DIR. They are in a temporary directory, but the sessions are real.
	zmxDefaults []string
}

func (m Machine) bounds() (bounds, error) {
	home, err := os.Stat(m.Home)
	if err != nil {
		return bounds{}, fmt.Errorf("can't tell the account's home directory: %w", err)
	}
	aboveHome, err := above(m.Home)
	if err != nil {
		return bounds{}, fmt.Errorf("can't tell the account's home directory: %w", err)
	}
	return bounds{homePath: m.Home, home: home, roots: m.roots(aboveHome), zmxDefaults: m.zmxDefaults()}, nil
}

// roots is the directories there of those m says are scratch, leaving out any
// that holds the home directory, as / does.
func (m Machine) roots(aboveHome []fs.FileInfo) []fs.FileInfo {
	var roots []fs.FileInfo
	for _, dir := range append(slices.Clone(m.Temp), m.lookup(RootVar)) {
		info, err := os.Stat(dir)
		if filepath.IsAbs(dir) && err == nil && !holds(aboveHome, info) {
			roots = append(roots, info)
		}
	}
	return roots
}

// zmxDefaults is each directory zmx would use with no ZMX_DIR: m's own, then
// those of a process that lacks what m has.
func (m Machine) zmxDefaults() []string {
	var dirs []string
	environ := slices.Clone(m.Environ)
	for _, name := range []string{zmxDirVar, "XDG_RUNTIME_DIR", "TMPDIR"} {
		environ = slices.DeleteFunc(environ, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
		if dir, err := resolve(zmx.DirFor(environ)); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// judge returns why p isn't scratch.
func (b bounds) judge(p xdg.Place) error {
	if !p.Named {
		return fmt.Errorf("%s is unset, which means %q", p.Variable, p.Path)
	}
	holders, err := above(p.Path)
	if err != nil {
		return fmt.Errorf("%s is %q, which can't be followed: %w", p.Variable, p.Path, err)
	}
	switch {
	case holds(holders, b.home):
		return fmt.Errorf("%s is %q, in the home directory %s", p.Variable, p.Path, b.homePath)
	case !slices.ContainsFunc(b.roots, func(root fs.FileInfo) bool { return holds(holders, root) }):
		return fmt.Errorf("%s is %q, in no scratch directory", p.Variable, p.Path)
	case p.Variable == zmxDirVar && b.isZmxDefault(p.Path):
		return fmt.Errorf("%s is %q, where zmx keeps sessions by default", p.Variable, p.Path)
	}
	return nil
}

func (b bounds) isZmxDefault(path string) bool {
	dir, err := resolve(path)
	return err != nil || slices.ContainsFunc(b.zmxDefaults, func(fallback string) bool { return samePlace(dir, fallback) })
}

// samePlace reports whether two resolved paths are one directory, or would be
// were it made: a volume that ignores case has one by either spelling.
func samePlace(a, b string) bool {
	aInfo, aErr := os.Lstat(a)
	bInfo, bErr := os.Lstat(b)
	if aErr == nil && bErr == nil {
		return os.SameFile(aInfo, bInfo)
	}
	return a != filepath.Dir(a) && b != filepath.Dir(b) &&
		strings.EqualFold(filepath.Base(a), filepath.Base(b)) && samePlace(filepath.Dir(a), filepath.Dir(b))
}

// resolve is the absolute path with every link in it followed, as the system
// would follow it to open or make the file, and the part that isn't there yet
// as written. It fails where it can't tell where the path leads: a link to
// nothing, which making the file would follow, and a .., which past a link
// means one directory to the system and another to a cleaned path.
func resolve(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("it is relative")
	}
	if slices.Contains(strings.Split(path, string(filepath.Separator)), "..") {
		return "", errors.New("it holds a parent step, \"..\"")
	}
	path = filepath.Clean(path)
	followed, err := filepath.EvalSymlinks(path)
	if err == nil {
		return followed, nil
	}
	if !absent(err) {
		return "", err
	}
	if _, err := os.Lstat(path); err == nil {
		return "", errors.New("it is a link to nothing")
	} else if !absent(err) {
		return "", err
	}
	parent, err := resolve(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

// above is the directories holding path once every link in it is followed,
// leaving out those not there. Identities rather than names tell them apart: a
// volume that ignores case, or a firmlink, spells one directory several ways.
func above(path string) ([]fs.FileInfo, error) {
	dir, err := resolve(path)
	if err != nil {
		return nil, err
	}
	var infos []fs.FileInfo
	for dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
		switch info, err := os.Lstat(dir); {
		case err == nil:
			infos = append(infos, info)
		case !absent(err):
			return nil, err
		}
	}
	return infos, nil
}

func holds(infos []fs.FileInfo, dir fs.FileInfo) bool {
	return slices.ContainsFunc(infos, func(info fs.FileInfo) bool { return os.SameFile(info, dir) })
}

// absent reports an error that means nothing is at the path. A path beneath a
// file, as a test's poisoned zmx directory is, reports ENOTDIR.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
