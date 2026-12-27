package resolver_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/resolver"
)

func TestFindTerm(t *testing.T) {
	for name, tt := range map[string]struct {
		term, text string
		// want is text with each place marked.
		want string
	}{
		"in any case":                       {"HAR", "charter Harbour", "c[har]ter [Har]bour"},
		"the spaces about it no part":       {" har ", "charter", "c[har]ter"},
		"a space within it is":              {"a b", "a b ab", "[a b] ab"},
		"none":                              {"web", "harbour", "harbour"},
		"nothing sought":                    {" ", "a b", "a b"},
		"touching, as one":                  {"ab", "ababx", "[abab]x"},
		"overlapping, as one":               {"aa", "aaa b aa", "[aaa] b [aa]"},
		"a letter longer in the other case": {"i", "İx", "[İ]x"},
		"after one that is":                 {"x", "ȺⱯİx", "ȺⱯİ[x]"},
		"wide letters":                      {"計", "設計 web", "設[計] web"},
		"no wildcard":                       {"*", "a*b", "a[*]b"},
		"past bytes that are no letter":     {"b", "a\xffb", "a\xff[b]"},
	} {
		t.Run(name, func(t *testing.T) {
			var got strings.Builder
			at := 0
			for _, span := range resolver.FindTerm(tt.term, tt.text) {
				got.WriteString(tt.text[at:span.From] + "[" + tt.text[span.From:span.To] + "]")
				at = span.To
			}
			got.WriteString(tt.text[at:])
			if got.String() != tt.want {
				t.Errorf("FindTerm(%q, %q) marks %q, want %q", tt.term, tt.text, got.String(), tt.want)
			}
		})
	}
}

// What finds a session and what is marked in it are the one rule.
func TestASessionIsFoundExactlyWhereItsFieldsHoldTheTerm(t *testing.T) {
	subject := resolver.SearchSubject{Label: "Fix İt", Name: "web-abc", Dir: "/srv/me/Shop", Place: "harbour/web"}
	for _, term := range []string{"fix", "it", "i̇t", "ABC", "~/shop", "/srv", "bour/w", "abc/srv", "", " "} {
		marked := slices.ContainsFunc(resolver.SearchFields("/srv/me", subject), func(field string) bool {
			return len(resolver.FindTerm(term, field)) > 0
		})
		if found := resolver.MatchesSearchTerm("/srv/me", term, subject); found != marked {
			t.Errorf("%q finds it %v, but is marked in it %v", term, found, marked)
		}
	}
}
