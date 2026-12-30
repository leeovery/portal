package theme_test

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/theme"
	"github.com/lucasb-eyer/go-colorful"
)

// palettePort is a built-in in a palette somebody else published. What is neither
// corrected nor invented is as they have it.
type palettePort struct {
	slug string
	// credit is what the file's header names: the theme, then where it is from.
	credit []string
	// values are in the order of theme.TokenNames.
	values string
	// corrected is each token whose published colour falls short of a floor, with that
	// colour.
	corrected map[string]string
	invented  []string
}

var palettePorts = []palettePort{
	{
		slug:   "nord-light",
		credit: []string{"Nord Light", "https://www.nordtheme.com/", "https://github.com/mbadolato/iTerm2-Color-Schemes"},
		values: `#2E3440 #3B4252 #4C566A #5E687D #778197 #A7B2C9 #2E3440
			#916D8A #205867 #496B95 #816424 #4C6336 #A74C56
			#E5E9F0 #C0D9E3 #E8DCC3 #D8DEE9 #CAD0DC #2E3440`,
		corrected: map[string]string{
			"accent.primary":    "#B48EAD",
			"accent.mode":       "#5E81AC",
			"accent.attention":  "#EBCB8B",
			"state.positive":    "#A3BE8C",
			"state.destructive": "#BF616A",
		},
		invented: []string{"text.muted", "text.subtle", "text.faint", "accent.key", "bg.selection", "bg.attention", "border"},
	},
	{
		slug:   "gitlab-light",
		credit: []string{"GitLab Light", "https://github.com/mbadolato/iTerm2-Color-Schemes"},
		values: `#303030 #434343 #565656 #707070 #8C8C8C #BDBDBD #303030
			#583CAC #006CD8 #00798A #AF551D #007436 #A31700
			#FAFAFF #E4DEF9 #FBE8DB #E9E9EE #D6D6DE #303030`,
		corrected: map[string]string{
			"state.positive": "#0A7F3D",
		},
		invented: []string{"text.secondary", "text.muted", "text.subtle", "text.faint", "bg.selection", "bg.attention", "bg.subtle", "border"},
	},
	{
		slug:   "catppuccin-mocha",
		credit: []string{"Catppuccin Mocha", "https://github.com/catppuccin/catppuccin"},
		values: `#CDD6F4 #BAC2DE #A6ADC8 #9399B2 #6C7086 #585B70 #CDD6F4
			#CBA6F7 #89B4FA #89DCEB #F9E2AF #A6E3A1 #F38BA8
			#1E1E2E #3B3D4F #2B2A36 #313244 #45475A #F9E2AF`,
		invented: []string{"bg.selection", "bg.attention"},
	},
	{
		slug:   "catppuccin-latte",
		credit: []string{"Catppuccin Latte", "https://github.com/catppuccin/catppuccin"},
		values: `#4C4F69 #53566F #5B5E76 #6A6D82 #7C7F93 #ACB0BE #4C4F69
			#8839EF #1B63F2 #0075A5 #9D6000 #1B6F00 #D20F39
			#EFF1F5 #D8DAE1 #ECDFCE #CCD0DA #BCC0CC #4C4F69`,
		corrected: map[string]string{
			"text.tertiary":    "#5C5F77",
			"text.muted":       "#6C6F85",
			"accent.key":       "#1E66F5",
			"accent.mode":      "#04A5E5",
			"accent.attention": "#DF8E1D",
			"state.positive":   "#40A02B",
		},
		invented: []string{"text.secondary", "bg.selection", "bg.attention"},
	},
	{
		slug:   "gruvbox-dark",
		credit: []string{"gruvbox dark", "https://github.com/morhetz/gruvbox"},
		values: `#EBDBB2 #D5C4A1 #BDAE93 #A89984 #7C6F64 #665C54 #FBF1C7
			#FABD2F #83A598 #D3869B #FE8019 #B8BB26 #FF4F39
			#282828 #3C3836 #373228 #32302F #504945 #FBF1C7`,
		corrected: map[string]string{
			"state.destructive": "#FB4934",
		},
		invented: []string{"bg.attention"},
	},
	{
		slug:   "gruvbox-light",
		credit: []string{"gruvbox light", "https://github.com/morhetz/gruvbox"},
		values: `#3C3836 #504945 #665C54 #786B61 #928374 #BDAE93 #282828
			#AE6F04 #076678 #8F3F71 #AF3A03 #686300 #9D0006
			#FBF1C7 #EBDBB2 #F2DB9E #F2E5BC #D5C4A1 #3C3836`,
		corrected: map[string]string{
			"text.muted":     "#7C6F64",
			"accent.primary": "#B57614",
			"state.positive": "#79740E",
		},
		invented: []string{"bg.attention"},
	},
	{
		slug:   "rose-pine",
		credit: []string{"Rosé Pine", "https://rosepinetheme.com/"},
		values: `#E0DEF4 #C6C3DC #AAA7C2 #908CAA #6E6A86 #524F67 #E0DEF4
			#EBBCBA #9CCFD8 #C4A7E7 #F6C177 #95B1AC #EB6F92
			#191724 #3F374F #28232A #26233A #403D52 #F6C177`,
		invented: []string{"text.secondary", "text.tertiary", "bg.selection", "bg.attention"},
	},
	{
		slug:   "rose-pine-dawn",
		credit: []string{"Rosé Pine Dawn", "https://rosepinetheme.com/"},
		values: `#464261 #575372 #605C7A #716D8B #908B9D #CECACD #464261
			#286983 #3B7984 #7D6795 #9E6300 #496964 #A7586F
			#FAF4ED #E6DDE0 #F7E4CC #F1E8E0 #DFDAD9 #464261`,
		corrected: map[string]string{
			"text.muted":        "#797593",
			"text.subtle":       "#9893A5",
			"accent.key":        "#56949F",
			"accent.mode":       "#907AA9",
			"accent.attention":  "#EA9D34",
			"state.positive":    "#6D8F89",
			"state.destructive": "#B4637A",
			"bg.subtle":         "#F2E9E1",
		},
		invented: []string{"text.secondary", "text.tertiary", "bg.selection", "bg.attention"},
	},
	{
		slug:   "github-dark",
		credit: []string{"GitHub Dark", "https://primer.style/product/primitives/color/", "https://github.com/primer/primitives"},
		values: `#F0F6FC #D1D7E0 #B7BDC8 #9198A1 #656C76 #3D444D #FFFFFF
			#4493F8 #1CB0AB #AB7DF8 #D29922 #3FB950 #F85149
			#0D1117 #172E4E #241F15 #212830 #3D444D #E3B341`,
		invented: []string{"bg.selection", "bg.attention"},
	},
	{
		slug:   "github-light",
		credit: []string{"GitHub Light", "https://primer.style/product/primitives/color/", "https://github.com/primer/primitives"},
		values: `#1F2328 #393F46 #454C54 #59636E #818B98 #C8D1DA #1F2328
			#0969DA #106E75 #8250DF #9A6700 #107932 #D1242F
			#FFFFFF #D4EBFF #FDEFA8 #EFF2F5 #D1D9E0 #1F2328`,
		corrected: map[string]string{
			"state.positive": "#1A7F37",
		},
		invented: []string{"bg.selection", "bg.attention"},
	},
}

func isPalettePort(slug string) bool {
	return slices.ContainsFunc(palettePorts, func(port palettePort) bool { return port.slug == slug })
}

func TestPalettePorts_ValuesArePinned(t *testing.T) {
	for _, port := range palettePorts {
		got, rejection, found := theme.Loader{}.LoadBuiltin(port.slug)
		if !found || rejection != nil {
			t.Errorf("LoadBuiltin(%q) = (rejection %v, found %t), want the embedded built-in", port.slug, rejection, found)
			continue
		}
		want := strings.Fields(port.values)
		for i, token := range got.Theme.All() {
			if i >= len(want) || token.Value != want[i] {
				t.Errorf("%s: %s = %s, want value %d of %v", port.slug, token.Name, token.Value, i+1, want)
			}
		}
	}
}

func TestPalettePorts_CorrectionsAndInventionsCarryComments(t *testing.T) {
	for _, port := range palettePorts {
		t.Run(port.slug, func(t *testing.T) {
			text := readBuiltinFile(t, port.slug)
			records := []derivationRecord{}
			for _, token := range slices.Sorted(maps.Keys(port.corrected)) {
				records = append(records, derivationRecord{
					kind: "correction", marker: correctionMarker,
					token: token, shipped: valueFor(t, text, token),
					figures: []string{port.corrected[token], "floor", "Oklab"},
				})
			}
			for _, token := range port.invented {
				records = append(records, derivationRecord{kind: "invention", marker: inventionMarker, token: token, shipped: valueFor(t, text, token)})
			}
			assertDerivationRecords(t, text, records, fmt.Sprintf("the port has %d corrections and %d inventions", len(port.corrected), len(port.invented)))
		})
	}
}

func TestPalettePorts_HeaderCreditsThePaletteAndCountsWhatIsNotIts(t *testing.T) {
	for _, port := range palettePorts {
		header := unwrapped(leadingCommentBlock(t, builtinPath(port.slug), readBuiltinFile(t, port.slug)))

		corrected, published := fmt.Sprint(len(port.corrected)), len(theme.TokenNames())-len(port.corrected)-len(port.invented)
		if len(port.corrected) == 0 {
			corrected = "none"
		}
		counts := fmt.Sprintf("%d values are as published, %s corrected and %d invented", published, corrected, len(port.invented))
		for _, phrase := range append(slices.Clone(port.credit), counts) {
			if !strings.Contains(header, phrase) {
				t.Errorf("%s: the header omits %q:\n%s", port.slug, phrase, header)
			}
		}
	}
}

// A colour that isn't as published is one that can't be, and is as near as its floors let
// it be: moved in lightness alone, and falling short again if moved any way back.
func TestPalettePorts_ACorrectionIsNeededAndNoMoreThanItTakes(t *testing.T) {
	const (
		rounding = 0.003 // The distance in Oklab six digits can be from the colour they stand for.
		stepBack = 0.005 // Oklab lightness.
	)
	for _, port := range palettePorts {
		for _, token := range slices.Sorted(maps.Keys(port.corrected)) {
			t.Run(port.slug+"/"+token, func(t *testing.T) {
				published, shipped := parsed(t, port.corrected[token]), parsed(t, valueFor(t, readBuiltinFile(t, port.slug), token))
				if !fallsShort(t, withValue(t, port.slug, token, published)) {
					t.Fatalf("%s clears every floor as published, so it needs no correction", published.Hex())
				}

				wasL, wasChroma, wasHue := published.OkLch()
				l, chroma, hue := shipped.OkLch()
				moved := inSRGB(l, wasChroma, wasHue)
				if off := oklabDistance(t, shipped.Hex(), moved.Hex()); off > rounding {
					t.Errorf("%s is %.4f from %s, which is %s at its lightness, want no more than rounding", shipped.Hex(), off, moved.Hex(), published.Hex())
				}
				if math.Abs(l-wasL) <= stepBack {
					return
				}
				back := colorful.OkLch(l+math.Copysign(stepBack, wasL-l), chroma, hue).Clamped()
				if !fallsShort(t, withValue(t, port.slug, token, back)) {
					t.Errorf("%s, nearer %s than the %s shipped, clears every floor too", back.Hex(), published.Hex(), shipped.Hex())
				}
			})
		}
	}
}

// inSRGB is the colour of a lightness, chroma and hue, with only as much of the chroma
// as sRGB has there.
func inSRGB(l, chroma, hue float64) colorful.Color {
	for ; chroma > 0; chroma -= 0.0005 {
		if c := colorful.OkLch(l, chroma, hue); c.IsValid() {
			return c
		}
	}
	return colorful.OkLch(l, 0, hue).Clamped()
}

// withValue is the built-in as it would be with token in colour c.
func withValue(t *testing.T, slug, token string, c colorful.Color) theme.Theme {
	t.Helper()

	text := readBuiltinFile(t, slug)
	was := fmt.Sprintf("\n%s = %s\n", token, valueFor(t, text, token))
	path := filepath.Join(t.TempDir(), "altered.theme")
	if err := os.WriteFile(path, []byte(strings.Replace(text, was, fmt.Sprintf("\n%s = %s\n", token, c.Hex()), 1)), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	loaded, rejection := theme.NewSilentLoader().LoadFile(path)
	if rejection != nil {
		t.Fatalf("LoadFile(%s) rejected %s with %s in %s: %v", path, slug, token, c.Hex(), rejection)
	}
	return loaded.Theme
}

// fallsShort reports whether anything drawn in th is under the floor it is held to.
func fallsShort(t *testing.T, th theme.Theme) bool {
	t.Helper()

	floors := append(foregroundFloors(th),
		canvasFloor{"text.subtle", th.TextSubtle.Value, floorLargeUI},
		canvasFloor{"bg.subtle", th.BgSubtle.Value, floorFillPerceptible})
	return slices.ContainsFunc(floors, func(f canvasFloor) bool { return contrastRatio(t, f.value, th.Canvas.Value) < f.floor }) ||
		slices.ContainsFunc(foregroundOnTintPairings(th), func(p tintPairing) bool { return contrastRatio(t, p.fg, p.bg) < p.floor })
}

// unwrapped is a comment block's words on one line.
func unwrapped(block string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(block, "\n#", "\n")), " ")
}
