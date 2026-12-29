package resolver

import (
	"errors"
	"fmt"
	"os"
	"slices"
)

// SessionLister returns the names of the user's live sessions, Portal's own
// left out. An error is treated as "no sessions".
type SessionLister interface {
	ListSessionNames() ([]string, error)
}

// KeptLookup judges which saved sessions are kept: not live, and ones a
// restore could make again. An error is treated as "not kept".
type KeptLookup interface {
	IsKept(name string) (bool, error)
	KeptNames() ([]string, error)
}

type AliasLookup interface {
	Get(name string) (string, bool)
	Keys() []string
}

type ZoxideQuerier interface {
	Query(terms string) (string, error)
}

type DirValidator interface {
	Exists(path string) bool
}

type QueryResult interface {
	queryResult()
}

type PathResult struct {
	Path   string
	Domain Domain
}

func (*PathResult) queryResult() {}

type SessionResult struct {
	Name   string
	Domain Domain
}

func (*SessionResult) queryResult() {}

// KeptResult is a name, asked for exactly or matched by a glob, whose saved
// session is kept and not live: the caller brings it back, then attaches it as
// it does a SessionResult.
type KeptResult struct {
	Name string
}

func (*KeptResult) queryResult() {}

// MissResult is a total miss: the caller hard-fails on it, with no implicit
// picker fallback.
type MissResult struct {
	Target string
}

func (*MissResult) queryResult() {}

type DirNotFoundError struct {
	Path string
}

func (e *DirNotFoundError) Error() string {
	return fmt.Sprintf("Directory not found: %s", e.Path)
}

type OSDirValidator struct{}

func (v *OSDirValidator) Exists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

type QueryResolver struct {
	sessions     SessionLister
	kept         KeptLookup
	resuming     ResumeLookup
	aliases      AliasLookup
	zoxide       ZoxideQuerier
	dirValidator DirValidator
	moved        func(path string) (string, bool)
}

// NewQueryResolver returns a resolver that keeps no saved session: WithKept
// gives one that does.
func NewQueryResolver(sessions SessionLister, aliases AliasLookup, zoxide ZoxideQuerier, dirValidator DirValidator) *QueryResolver {
	return &QueryResolver{
		sessions:     sessions,
		aliases:      aliases,
		zoxide:       zoxide,
		dirValidator: dirValidator,
	}
}

// WithKept is a copy of qr that resolves a name with a kept saved session, as
// kept judges it, to a *KeptResult; nil keeps none.
func (qr *QueryResolver) WithKept(kept KeptLookup) *QueryResolver {
	c := *qr
	c.kept = kept
	return &c
}

// WithMoved is a copy of qr that has moved say where a folder that isn't there has been
// moved to, if it has, before it fails for want of it; nil says so of none.
func (qr *QueryResolver) WithMoved(moved func(path string) (string, bool)) *QueryResolver {
	c := *qr
	c.moved = moved
	return &c
}

func (qr *QueryResolver) isExactSession(query string) bool {
	names, err := qr.sessions.ListSessionNames()
	if err != nil {
		return false
	}
	return slices.Contains(names, query)
}

func (qr *QueryResolver) isKept(query string) bool {
	if qr.kept == nil {
		return false
	}
	kept, err := qr.kept.IsKept(query)
	return err == nil && kept
}

func (qr *QueryResolver) keptNames() []string {
	if qr.kept == nil {
		return nil
	}
	names, err := qr.kept.KeptNames()
	if err != nil {
		return nil
	}
	return names
}

// exactName resolves query as an exact name: a live session's, then a kept
// saved session's. It is nil for neither.
func (qr *QueryResolver) exactName(query string) QueryResult {
	switch {
	case qr.isExactSession(query):
		return &SessionResult{Name: query, Domain: DomainSession}
	case qr.isKept(query):
		return &KeptResult{Name: query}
	}
	return nil
}

// Resolve applies the single-target chain: exact session name → kept saved
// session → path → alias → zoxide → miss. It does not expand globs — a glob
// matches nothing in the chain and falls through to a miss rather than
// silently taking a first match.
func (qr *QueryResolver) Resolve(query string) (QueryResult, error) {
	if r := qr.exactName(query); r != nil {
		return r, nil
	}

	if IsPathArgument(query) {
		return qr.ResolvePathPin(query)
	}

	if path, ok := qr.aliases.Get(query); ok {
		return qr.validatedPath(ExpandTilde(path), DomainAlias)
	}

	// A zoxide error (not installed, no match) falls through to the miss tail;
	// only the -z pin surfaces it.
	if path, err := qr.zoxide.Query(query); err == nil {
		return qr.validatedPath(path, DomainZoxide)
	}

	return &MissResult{Target: query}, nil
}

// expandSessions resolves pattern, a target holding glob characters, to one
// result per session it matches, the live ones first and then the kept, or a
// miss. A session's name can hold those characters too, so a pattern that is
// itself an exact name, live or kept, is that session alone.
//
// The kept names are read first, so one brought back between the two reads is
// in both rather than in neither. It is live, and counts once. Live sessions
// that can't be listed are a miss, never the kept matches alone, which would
// open some of what was asked for as if it were all.
func (qr *QueryResolver) expandSessions(pattern string) []QueryResult {
	if r := qr.exactName(pattern); r != nil {
		return []QueryResult{r}
	}
	kept := MatchGlob(pattern, qr.keptNames())
	names, err := qr.sessions.ListSessionNames()
	if err != nil {
		return []QueryResult{&MissResult{Target: pattern}}
	}
	live := MatchGlob(pattern, names)

	results := make([]QueryResult, 0, len(live)+len(kept))
	for _, name := range live {
		results = append(results, &SessionResult{Name: name, Domain: DomainGlob})
	}
	for _, name := range kept {
		if !slices.Contains(live, name) {
			results = append(results, &KeptResult{Name: name})
		}
	}
	if len(results) == 0 {
		return []QueryResult{&MissResult{Target: pattern}}
	}
	return results
}

// ResolveBareAll is the multi-target Resolve: a glob expands as
// expandSessions has it, and every failure is collected as a *MissResult so
// pre-flight reports all of them at once. The returned error is always nil.
func (qr *QueryResolver) ResolveBareAll(query string) ([]QueryResult, error) {
	if HasGlobMeta(query) {
		return qr.expandSessions(query), nil
	}

	r, err := qr.Resolve(query)
	if err != nil {
		return []QueryResult{&MissResult{Target: query}}, nil
	}
	return []QueryResult{r}, nil
}

// ResolveSessionPinAll is the multi-target ResolveSessionPin: a glob expands as
// in ResolveBareAll, and a miss is collected as a *MissResult instead of
// erroring. The returned error is always nil.
func (qr *QueryResolver) ResolveSessionPinAll(query string) ([]QueryResult, error) {
	if HasGlobMeta(query) {
		return qr.expandSessions(query), nil
	}

	if r := qr.exactName(query); r != nil {
		return []QueryResult{r}, nil
	}
	return []QueryResult{&MissResult{Target: query}}, nil
}

// ResolveAliasPinAll is the multi-target ResolveAliasPin: a glob expands over the
// alias-key namespace, one that is itself an exact key being that key alone, and
// a failure is collected as a *MissResult under the matched key so surviving keys
// still resolve. The returned error is always nil.
func (qr *QueryResolver) ResolveAliasPinAll(value string) ([]QueryResult, error) {
	keys := []string{value}
	if _, exact := qr.aliases.Get(value); !exact && HasGlobMeta(value) {
		keys = MatchGlob(value, qr.aliases.Keys())
	}
	if len(keys) == 0 {
		return []QueryResult{&MissResult{Target: value}}, nil
	}
	results := make([]QueryResult, 0, len(keys))
	for _, key := range keys {
		r, err := qr.ResolveAliasPin(key)
		if err != nil {
			r = &MissResult{Target: key}
		}
		results = append(results, r)
	}
	return results, nil
}

// ResolveSessionPin resolves query by exact session name only, a live session's
// or a kept saved session's — no other domain, no minting, no picker fallback.
// It does not expand globs, so a glob hard-fails rather than taking a first
// match.
func (qr *QueryResolver) ResolveSessionPin(query string) (QueryResult, error) {
	if r := qr.exactName(query); r != nil {
		return r, nil
	}

	return nil, fmt.Errorf("No session found: %s", query) //nolint:staticcheck // user-facing message per spec
}

// ResolvePathPin resolves dir in the path domain only, and always mints. It
// stats the literal path, so a directory whose name contains glob
// metacharacters is reachable here, unlike the same value as a bare positional.
func (qr *QueryResolver) ResolvePathPin(dir string) (QueryResult, error) {
	resolved, err := ResolvePath(dir)
	if gone, ok := errors.AsType[*DirNotFoundError](err); ok {
		return qr.movedPath(gone, DomainPath)
	}
	if err != nil {
		return nil, err
	}
	return &PathResult{Path: resolved, Domain: DomainPath}, nil
}

// ResolveAliasPin resolves value in the alias domain only, by exact key, so an
// alias shadowed by a same-named session stays reachable. It does not expand
// globs. An unknown key hard-fails, a gone directory with *DirNotFoundError.
func (qr *QueryResolver) ResolveAliasPin(value string) (QueryResult, error) {
	path, ok := qr.aliases.Get(value)
	if !ok {
		return nil, unknownAliasError(value)
	}
	return qr.validatedPath(ExpandTilde(path), DomainAlias)
}

// ResolveZoxidePin resolves query in the zoxide domain only. Unlike the bare
// chain, which swallows zoxide failures, it returns ErrZoxideNotInstalled
// verbatim; any other failure hard-fails.
func (qr *QueryResolver) ResolveZoxidePin(query string) (QueryResult, error) {
	path, err := qr.zoxide.Query(query)
	if err != nil {
		if errors.Is(err, ErrZoxideNotInstalled) {
			return nil, ErrZoxideNotInstalled
		}
		return nil, fmt.Errorf("No zoxide match for: %s", query) //nolint:staticcheck // user-facing message per spec
	}
	return qr.validatedPath(path, DomainZoxide)
}

func unknownAliasError(value string) error {
	return fmt.Errorf("No alias found: %s", value) //nolint:staticcheck // user-facing message per spec
}

func (qr *QueryResolver) validatedPath(path string, domain Domain) (QueryResult, error) {
	if !qr.dirValidator.Exists(path) {
		return qr.movedPath(&DirNotFoundError{Path: path}, domain)
	}
	return &PathResult{Path: path, Domain: domain}, nil
}

// movedPath is where the folder gone names has moved to, or gone itself.
func (qr *QueryResolver) movedPath(gone *DirNotFoundError, domain Domain) (QueryResult, error) {
	if qr.moved != nil {
		if to, ok := qr.moved(gone.Path); ok && qr.dirValidator.Exists(to) {
			return &PathResult{Path: to, Domain: domain}, nil
		}
	}
	return nil, gone
}
