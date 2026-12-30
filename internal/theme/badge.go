package theme

// Badge is the theme picker's `●` marker: what is set, as distinct from the row
// highlighted. A badge legitimately sits on an unselectable row (a theme picked, and
// broken since), so never infer selectability from one.
type Badge int

const (
	BadgeNone Badge = iota
	// BadgeConstant is the constant setting's — one slug, no slot.
	BadgeConstant
	BadgeLight
	BadgeDark
	// BadgeBoth is one row carrying both slots, because both name the same slug.
	BadgeBoth
)

// Badges is which slug carries a `●`, in which shape: those keys holds that are in
// force, never what stands in for one that can't be loaded.
func Badges(keys RawKeys) map[string]Badge {
	inForce := InForceKeys(keys)
	badges := make(map[string]Badge, len(inForce))
	for _, key := range inForce {
		badges[key.Value] = badgeOf(key)
	}
	return badges
}

func badgeOf(key InForceKey) Badge {
	switch {
	case key.Both:
		return BadgeBoth
	case key.Slot == SlotLight:
		return BadgeLight
	case key.Slot == SlotDark:
		return BadgeDark
	}
	return BadgeConstant
}

// BadgeKey is the value a Row is looked up in Badges' map by: the row's
// Identity, except a reserved-name rejection returns "" — its slug equals the
// built-in's, and an identity lookup would paint `●` on both rows. Look badges
// up through this method, never via Slug directly, or that double-badge reopens.
func (r Row) BadgeKey() string {
	if r.Rejection != nil && r.Rejection.Reason == ReasonReservedName {
		return ""
	}
	return r.Identity()
}
