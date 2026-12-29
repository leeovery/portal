package theme

import (
	"image/color"

	"github.com/charmbracelet/colorprofile"
	"github.com/lucasb-eyer/go-colorful"
)

// LeastTint is the least contrast bg.selection has against canvas where it alone tells
// the highlighted row.
const LeastTint = 1.20

// TintTells reports whether bg.selection stands out from canvas by LeastTint, both as a
// terminal of profile draws them. One not known yet is taken to draw them as they are.
func (t Theme) TintTells(profile colorprofile.Profile) bool {
	if profile == colorprofile.Unknown {
		profile = colorprofile.TrueColor
	}
	tint, canvas := profile.Convert(t.BgSelection.Color()), profile.Convert(t.Canvas.Color())
	if tint == nil || canvas == nil {
		return false
	}
	a, b := luminance(tint), luminance(canvas)
	return (max(a, b)+0.05)/(min(a, b)+0.05) >= LeastTint
}

// luminance is c's relative luminance, by WCAG.
func luminance(c color.Color) float64 {
	drawn, _ := colorful.MakeColor(c)
	r, g, b := drawn.LinearRgb()
	return 0.2126*r + 0.7152*g + 0.0722*b
}
