package theme

// DirThemeSource is the theme picker's seam onto one themes directory. It closes
// over the directory — path resolution belongs to the caller that owns the
// config chain — and adds no policy of its own.
type DirThemeSource struct {
	Loader Loader

	// An empty Dir behaves as an absent directory: the picker still opens and
	// lists every built-in.
	Dir string
}

func (e DirThemeSource) Open(keys RawKeys) (Enumeration, Union) {
	return e.assembler().Open(e.Dir, keys)
}

func (e DirThemeSource) Reassemble(enumeration Enumeration, keys RawKeys) Union {
	return e.assembler().Reassemble(enumeration, keys)
}

// Resolve re-runs construction's per-slot resolution against the retained
// enumeration, so the applied theme and the cursor row derive from one
// answer. It must not consult Dir: a read here would be another parse of the
// same slug, free to disagree.
func (e DirThemeSource) Resolve(enumeration Enumeration, keys RawKeys) (Resolution, error) {
	setting, _ := ResolveSetting(keys)
	return e.Loader.ResolveNominationFrom(enumeration, setting)
}

func (e DirThemeSource) assembler() Assembler {
	return Assembler{Loader: e.Loader}
}
