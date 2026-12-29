package alias

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/log"
)

// The op verb is both the slog message and a required "op" attr, so the
// `aliases: <verb>` grep idiom and `grep op=set` filtering both work.
var logger = log.For("aliases")

type Alias struct {
	Name string
	Path string
}

type Store struct {
	path    string
	aliases map[string]string
}

func NewStore(path string) *Store {
	return &Store{
		path:    path,
		aliases: make(map[string]string),
	}
}

// ErrUnstorable refuses an alias its line would not read back as.
var ErrUnstorable = errors.New(`an alias is one name=path line: its name can't hold "=" or start with a space, its path can't end with one, and neither can hold a line break`)

// Load reads aliases from the flat name=path file, returning an empty map when
// the file is missing or empty. Duplicate names are last-wins, and a line that
// is no name=path is passed over.
func (s *Store) Load() (map[string]string, error) {
	if _, err := s.read(); err != nil {
		return nil, err
	}
	return s.aliases, nil
}

// read takes in the file's aliases and returns its lines, each with its own
// line ending, so a mutation can change one and write the rest back as they are.
func (s *Store) read() ([]string, error) {
	data, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("failed to read aliases file: %w", err)
	}

	lines := slices.Collect(strings.Lines(string(data)))
	s.take(lines)
	return lines, nil
}

func (s *Store) take(lines []string) {
	s.aliases = make(map[string]string)
	for _, line := range lines {
		if a, ok := parseLine(line); ok {
			s.aliases[a.Name] = a.Path
		}
	}
}

func parseLine(line string) (Alias, bool) {
	name, path, ok := strings.Cut(strings.TrimSpace(line), "=")
	return Alias{Name: name, Path: path}, ok
}

// formatLine is the line a is stored as, or ErrUnstorable when it would read
// back as anything else.
func formatLine(a Alias) (string, error) {
	line := a.Name + "=" + a.Path
	if stored, _ := parseLine(line); stored != a || strings.ContainsAny(line, "\r\n") {
		return "", ErrUnstorable
	}
	return line + "\n", nil
}

// write atomically replaces the file with lines, creating the parent directory
// if needed, and takes in what it wrote.
func (s *Store) write(lines []string) error {
	if err := fileutil.AtomicWrite(s.path, []byte(strings.Join(lines, "")), fileutil.ReportUnsynced(warnUnsynced)); err != nil {
		return err
	}
	s.take(lines)
	return nil
}

// warnUnsynced logs a write that landed though the directory sync after its
// rename failed: the mutation stands, and logs as written.
func warnUnsynced(err error) {
	logger.Warn("unsynced", "op", "unsynced", "error", err, "error_class", fileutil.ClassifyWriteError(err))
}

// Get returns the path of the alias name as last read.
func (s *Store) Get(name string) (string, bool) {
	path, ok := s.aliases[name]
	return path, ok
}

// SetAndSave adds or updates an alias in the file as it stands now, not as it was
// last loaded, and emits the audit breadcrumb. Only the alias's own line changes,
// and a new alias goes at the end. Re-setting an alias to the path it already has
// is a no-op: the file is left untouched. An alias that can't be stored is
// ErrUnstorable, with nothing read or written. via records the mutation origin:
// cli or internal.
func (s *Store) SetAndSave(name, path, via string) error {
	line, err := formatLine(Alias{Name: name, Path: path})
	if err != nil {
		return err
	}

	lines, err := s.readForMutation("set", name, via)
	if err != nil {
		return err
	}

	existing, present := s.aliases[name]
	if present && existing == path {
		logger.Debug("set-noop", "op", "set-noop", "alias", name, "via", via)
		return nil
	}

	op := "set"
	if present {
		op = "modify"
	}

	err = s.write(withLine(lines, name, line))
	tellWritten(op, Alias{Name: name, Path: path}, via, err)
	return err
}

// tellWritten logs a, as op left it, in a write that failed with err, or landed with
// none.
func tellWritten(op string, a Alias, via string, err error) {
	attrs := []any{"op", op, "alias", a.Name, "value", a.Path, "via", via}
	if err != nil {
		logger.Warn(op, append(attrs, "error", err, "error_class", fileutil.ClassifyWriteError(err))...)
		return
	}
	logger.Info(op, attrs...)
}

// withLine puts line in place of name's last line, the one that holds, or after
// every other when name has none.
func withLine(lines []string, name, line string) []string {
	for i, l := range slices.Backward(lines) {
		if names(l, name) {
			lines[i] = line
			return lines
		}
	}
	if last := len(lines) - 1; last >= 0 && !strings.HasSuffix(lines[last], "\n") {
		lines[last] += "\n"
	}
	return append(lines, line)
}

func names(line, name string) bool {
	a, ok := parseLine(line)
	return ok && a.Name == name
}

// DeleteAndSave removes an alias from the file as it stands now, with every line
// naming it, and emits the audit breadcrumb. Deleting an absent name returns
// (false, nil) without writing the file or emitting: there is no mutation to
// audit.
func (s *Store) DeleteAndSave(name, via string) (existed bool, err error) {
	lines, err := s.readForMutation("rm", name, via)
	if err != nil {
		return false, err
	}
	return s.deleteFrom(lines, name, via)
}

// DeleteNaming is DeleteAndSave for an alias whose path, in the file as it stands
// now, ours holds of. One naming any other is kept, elsewhere being that path.
func (s *Store) DeleteNaming(name, via string, ours func(path string) bool) (elsewhere string, err error) {
	lines, err := s.readForMutation("rm", name, via)
	if err != nil {
		return "", err
	}
	if path, ok := s.aliases[name]; ok && !ours(path) {
		return path, nil
	}
	_, err = s.deleteFrom(lines, name, via)
	return "", err
}

// Relocate gives each alias the path now has for it, in the file as it stands. Only the
// path in the alias's own line changes. One whose new path no line can hold keeps its
// old. via records the mutation origin. A file it can't read or write is its caller's to
// log: the daemon tries again each minute.
func (s *Store) Relocate(now func(Alias) (path string), via string) error {
	lines, err := s.read()
	if err != nil {
		return err
	}
	var made []Alias
	for i, line := range lines {
		was, ok := parseLine(line)
		if !ok {
			continue
		}
		a := Alias{Name: was.Name, Path: now(was)}
		if a == was {
			continue
		}
		if _, err := formatLine(a); err != nil {
			logger.Warn("modify", "op", "modify", "alias", a.Name, "value", a.Path, "via", via, "error", err)
			continue
		}
		lines[i] = strings.Replace(line, "="+was.Path, "="+a.Path, 1)
		made = append(made, a)
	}
	if len(made) == 0 {
		return nil
	}
	if err := s.write(lines); err != nil {
		return fmt.Errorf("failed to write aliases file: %w", err)
	}
	for _, a := range made {
		tellWritten("modify", a, via, nil)
	}
	return nil
}

func (s *Store) deleteFrom(lines []string, name, via string) (existed bool, err error) {
	if _, ok := s.aliases[name]; !ok {
		return false, nil
	}

	lines = slices.DeleteFunc(lines, func(line string) bool { return names(line, name) })
	if err := s.write(lines); err != nil {
		logger.Warn("rm", "op", "rm", "alias", name, "via", via,
			"error", err, "error_class", fileutil.ClassifyWriteError(err))
		return true, err
	}

	logger.Info("rm", "op", "rm", "alias", name, "via", via)
	return true, nil
}

// readForMutation is a mutation's read. One that fails is written as the
// mutation's WARN under op, with no error_class: nothing reached the write phases
// it classifies.
func (s *Store) readForMutation(op, name, via string) ([]string, error) {
	lines, err := s.read()
	if err != nil {
		logger.Warn(op, "op", op, "alias", name, "via", via, "error", err)
		return nil, err
	}
	return lines, nil
}

// Keys returns all alias names sorted — the key namespace for glob enumeration,
// without List's name-to-path shape.
func (s *Store) Keys() []string {
	keys := make([]string, 0, len(s.aliases))
	for name := range s.aliases {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	return keys
}

// List returns all aliases sorted by name.
func (s *Store) List() []Alias {
	result := make([]Alias, 0, len(s.aliases))
	for name, path := range s.aliases {
		result = append(result, Alias{Name: name, Path: path})
	}

	slices.SortFunc(result, func(a, b Alias) int {
		return strings.Compare(a.Name, b.Name)
	})

	return result
}
