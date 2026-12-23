package state

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

// ErrUnsafeName refuses a session name that is not a single path element, and
// so can't name a file of its own in the state directory: an empty name, "."
// or "..", or one holding a "/" or NUL.
var ErrUnsafeName = errors.New("session name can't name a state file")

// ErrNoCreation refuses a scrollback or screen file for a session whose
// creation is not known: the file is named by its creation, so another
// creation's never stands for it.
var ErrNoCreation = errors.New("session has no recorded creation to name its scrollback or screen by")

// ErrForeignScrollback refuses a scrollback file an index entry names that is
// not one SessionScrollbackFile names for the entry's session, which only a
// hand edit makes. Nothing removes or reads it on the entry's behalf.
var ErrForeignScrollback = errors.New("scrollback file is not one Portal names for the session")

// ErrForeignScreen is ErrForeignScrollback for the screen file an entry names,
// one SessionScreenFile doesn't name for its session.
var ErrForeignScreen = errors.New("screen file is not one Portal names for the session")

// What the names of a creation's two files in the scrollback directory end in.
const (
	scrollbackSuffix = ".bin"
	screenSuffix     = ".screen"
)

// stemHashLen is how many hex digits of the name's hash a file stem carries.
const stemHashLen = 12

func checkFileName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return fmt.Errorf("%w: %q", ErrUnsafeName, name)
	}
	return nil
}

// fileStem is the name of a session's files in the state directory: the
// session's name, then a hash of its exact bytes. A filesystem that folds
// case or Unicode normalisation takes Foo and foo for one file name, but their
// stems differ in the hash, so neither session's file stands for the other's.
func fileStem(name string) string {
	sum := sha256.Sum256([]byte(name))
	return name + "-" + hex.EncodeToString(sum[:])[:stemHashLen]
}

// SessionStem is fileStem of name, for a file of the session's that another
// package keeps under the state directory. A name that is not a single path
// element is refused with ErrUnsafeName.
func SessionStem(name string) (string, error) {
	if err := checkFileName(name); err != nil {
		return "", err
	}
	return fileStem(name), nil
}

// nameOfStem is the session a file stem is fileStem of, and false for a file
// name that is no session's stem.
func nameOfStem(stem string) (string, bool) {
	i := strings.LastIndexByte(stem, '-')
	if i < 0 {
		return "", false
	}
	name := stem[:i]
	if checkFileName(name) != nil || fileStem(name) != stem {
		return "", false
	}
	return name, true
}

// SessionScrollbackFile is the scrollback file an index entry records for the
// session's creation, created, running pid: relative to the state directory,
// forward-slashed, and named by the creation, so each creation of a name
// writes a file of its own and forgetting one removes no other's. A name that
// is not a single path element is refused with ErrUnsafeName, and a zero
// creation with ErrNoCreation.
func SessionScrollbackFile(name string, created time.Time, pid int) (string, error) {
	return creationFile(name, created, pid, scrollbackSuffix)
}

// SessionScreenFile is the file an index entry records for the last screen of
// a full-screen program the session's creation ran: SessionScrollbackFile's
// name for that creation, ending .screen, refused as it is.
func SessionScreenFile(name string, created time.Time, pid int) (string, error) {
	return creationFile(name, created, pid, screenSuffix)
}

func creationFile(name string, created time.Time, pid int, suffix string) (string, error) {
	if err := checkFileName(name); err != nil {
		return "", err
	}
	if created.IsZero() {
		return "", fmt.Errorf("%w: %q", ErrNoCreation, name)
	}
	creation := created.UTC().Format(creationLayout) + "-" + strconv.Itoa(pid)
	return path.Join(scrollbackSubdir, fileStem(name)+"-"+creation+suffix), nil
}

const creationLayout = "20060102T150405.999999999Z"

// ScrollbackPath is the file in the state directory dir holding the
// scrollback e records. It refuses, with ErrForeignScrollback, a file
// SessionScrollbackFile names for no creation of e's session, and an entry
// recording none.
func ScrollbackPath(dir string, e sessionindex.Entry) (string, error) {
	return creationPath(dir, e.Name, e.ScrollbackFile, scrollbackSuffix, ErrForeignScrollback)
}

// ScreenPath is ScrollbackPath for the screen e records, refusing, with
// ErrForeignScreen, a file SessionScreenFile names for no creation of e's
// session, and an entry recording none.
func ScreenPath(dir string, e sessionindex.Entry) (string, error) {
	return creationPath(dir, e.Name, e.ScreenFile, screenSuffix, ErrForeignScreen)
}

func creationPath(dir, name, file, suffix string, foreign error) (string, error) {
	if err := checkFileName(name); err != nil {
		return "", err
	}
	base, ok := strings.CutPrefix(file, scrollbackSubdir+"/")
	if !ok || checkFileName(base) != nil || !namesCreation(base, fileStem(name), suffix) {
		return "", fmt.Errorf("%w: %q for %q", foreign, file, name)
	}
	return filepath.Join(dir, scrollbackSubdir, base), nil
}

// CaptureFile is a file of a session's in the scrollback directory: its
// transcript, or its full-screen program's last screen.
type CaptureFile struct {
	Session string
	Screen  bool
}

// ParseCaptureFile is what base, a file name in the scrollback directory, is:
// one SessionScrollbackFile or SessionScreenFile names for some creation of a
// session. It is false for any other, a legacy <name>.bin among them.
func ParseCaptureFile(base string) (CaptureFile, bool) {
	for i := range len(base) {
		if base[i] != '-' {
			continue
		}
		stem := base[:i]
		name, ok := nameOfStem(stem)
		if screen := namesCreation(base, stem, screenSuffix); ok && (screen || namesCreation(base, stem, scrollbackSuffix)) {
			return CaptureFile{Session: name, Screen: screen}, true
		}
	}
	return CaptureFile{}, false
}

// namesCreation reports whether base is the file name creationFile gives, with
// suffix, some creation of the session whose stem is stem.
func namesCreation(base, stem, suffix string) bool {
	rest, ok := strings.CutPrefix(base, stem+"-")
	if !ok {
		return false
	}
	rest, ok = strings.CutSuffix(rest, suffix)
	at, pid, cut := strings.Cut(rest, "-")
	if !ok || !cut {
		return false
	}
	_, timeErr := time.Parse(creationLayout, at)
	_, pidErr := strconv.Atoi(pid)
	return timeErr == nil && pidErr == nil
}
