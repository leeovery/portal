package theme_test

import (
	"maps"
	"testing"

	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

func TestBadges_AreOfTheKeysInForceAlone(t *testing.T) {
	for name, tt := range map[string]struct {
		keys theme.RawKeys
		want map[string]theme.Badge
	}{
		"one fixed":                   {theme.RawKeys{Theme: "nord"}, map[string]theme.Badge{"nord": theme.BadgeConstant}},
		"one fixed over a pair":       {theme.RawKeys{Theme: "nord", Light: "solar", Dark: "gruv"}, map[string]theme.Badge{"nord": theme.BadgeConstant}},
		"a pair":                      {theme.RawKeys{Light: "solar", Dark: "nord"}, map[string]theme.Badge{"solar": theme.BadgeLight, "nord": theme.BadgeDark}},
		"one slug in both halves":     {theme.RawKeys{Light: "nord", Dark: "nord"}, map[string]theme.Badge{"nord": theme.BadgeBoth}},
		"half a pair, no starter":     {theme.RawKeys{Dark: "nord"}, map[string]theme.Badge{"nord": theme.BadgeDark}},
		"nothing set, no starters":    {theme.RawKeys{}, map[string]theme.Badge{}},
		"a value that yields no slug": {theme.RawKeys{Light: "../evil", Dark: "nord"}, map[string]theme.Badge{"../evil": theme.BadgeLight, "nord": theme.BadgeDark}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := theme.Badges(tt.keys); got == nil || !maps.Equal(got, tt.want) {
				t.Errorf("Badges(%+v) = %v, want %v", tt.keys, badgeNames(got), badgeNames(tt.want))
			}
		})
	}
}

// The row of a value that yields no slug and its badge derive from the value by two paths,
// which must meet.
func TestBadges_CharsetRejectedValueKeepsItsBadge(t *testing.T) {
	const illegal = "../evil"
	keys := theme.RawKeys{Theme: illegal}
	_, union := theme.Assembler{Loader: nominationLoader()}.Open(t.TempDir(), keys)

	if row := onlyPersistedRow(t, union); theme.Badges(keys)[row.BadgeKey()] != theme.BadgeConstant {
		t.Errorf("the row's key %q has no badge in %v", row.BadgeKey(), badgeNames(theme.Badges(keys)))
	}
}

func TestBadgeKey_MatchesRowIdentity(t *testing.T) {
	tests := []struct {
		name string
		row  theme.Row
		want string
	}{
		{
			name: "a built-in",
			row:  theme.Row{Slug: theme.StarterDarkSlug, Source: theme.SourceBuiltin},
			want: theme.StarterDarkSlug,
		},
		{
			name: "a valid drop-in file",
			row:  theme.Row{Slug: "nord-lee", Filename: "nord-lee.theme", Source: theme.SourceFile},
			want: "nord-lee",
		},
		{
			name: "a not-found persisted slug",
			row:  theme.Row{Slug: "ghost", Source: theme.SourcePersisted, Rejection: &theme.Rejection{Reason: theme.ReasonNotFound}},
			want: "ghost",
		},
		{
			name: "a charset-rejected persisted value",
			row:  theme.Row{Persisted: "../evil", Source: theme.SourcePersisted, Rejection: &theme.Rejection{Reason: theme.ReasonBadName}},
			want: "../evil",
		},
		{
			name: "a bad-name file",
			row:  theme.Row{Filename: "Nord Lee.theme", Source: theme.SourceFile, Rejection: &theme.Rejection{Reason: theme.ReasonBadName}},
			want: "Nord Lee.theme",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.row.BadgeKey(); got != tt.want {
				t.Errorf("BadgeKey() = %q, want %q", got, tt.want)
			}
			if got, want := tt.row.BadgeKey(), tt.row.Identity(); got != want {
				t.Errorf("BadgeKey() = %q, want the row's identity %q", got, want)
			}
		})
	}
}

func TestBadgeKey_ReservedNameRowHasNone(t *testing.T) {
	t.Run("the method returns no key", func(t *testing.T) {
		row := theme.Row{
			Slug:      "nord",
			Filename:  "nord.theme",
			Source:    theme.SourceFile,
			Rejection: &theme.Rejection{Reason: theme.ReasonReservedName},
		}

		if got := row.BadgeKey(); got != "" {
			t.Errorf("BadgeKey() = %q, want no key — the rejected file is not what is persisted", got)
		}
		if got, want := row.Identity(), "nord"; got != want {
			t.Errorf("Identity() = %q, want %q — the row still IS the slug it collides on", got, want)
		}
		if got, want := row.SortKey(), "nord"; got != want {
			t.Errorf("SortKey() = %q, want %q — the row still sorts beside the built-in it collides with", got, want)
		}
	})

	t.Run("only one row of a collided pair can render the dot", func(t *testing.T) {
		dir := t.TempDir()
		themetest.Write(t, dir, "nord.theme", themetest.Lines())
		loader := nominationLoader()

		_, union := theme.Assembler{Loader: loader}.Open(dir, theme.RawKeys{Theme: "nord"})
		badges := theme.Badges(theme.RawKeys{Theme: "nord"})

		var badged []theme.Row
		for _, row := range union.Rows {
			if _, ok := badges[row.BadgeKey()]; ok {
				badged = append(badged, row)
			}
		}
		if len(badged) != 1 {
			t.Fatalf("%d rows match the badge map %v, want exactly 1 — only one marker may render: %v", len(badged), badgeNames(badges), rowFingerprints(union))
		}
		if badged[0].Source != theme.SourceBuiltin {
			t.Errorf("the badged row is %+v, want the built-in — the persisted slug resolved to it, not to the rejected file", badged[0])
		}
	})
}

func badgeNames(badges map[string]theme.Badge) map[string]string {
	names := make(map[string]string, len(badges))
	for key, badge := range badges {
		names[key] = badgeName(badge)
	}
	return names
}

func badgeName(badge theme.Badge) string {
	switch badge {
	case theme.BadgeConstant:
		return "BadgeConstant"
	case theme.BadgeLight:
		return "BadgeLight"
	case theme.BadgeDark:
		return "BadgeDark"
	case theme.BadgeBoth:
		return "BadgeBoth"
	default:
		return "BadgeNone"
	}
}
