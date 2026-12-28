package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

type palette struct{ wash, base, raised, hover, chosen, border, strong, text, muted, subtle, accent, danger, success, warning s.Color }

var (
	lightPalette = palette{s.Hex("#F5F4F0"), s.Hex("#FFFFFF"), s.Hex("#FFFFFF"), s.Hex("#ECEAE4"), s.Hex("#E8E6DF"), s.Hex("#E6E4DE"), s.Hex("#D2CFC7"), s.Hex("#1C1B18"), s.Hex("#6F6D66"), s.Hex("#9E9B93"), s.Hex("#2F6FED"), s.Hex("#D9383A"), s.Hex("#1F9D55"), s.Hex("#D97706")}
	darkPalette  = palette{s.Hex("#161615"), s.Hex("#1C1C1A"), s.Hex("#232320"), s.Hex("#2A2A27"), s.Hex("#30302C"), s.Hex("#2C2C29"), s.Hex("#3E3E39"), s.Hex("#EDECE8"), s.Hex("#9A9890"), s.Hex("#6E6C65"), s.Hex("#4C8DFF"), s.Hex("#EF5350"), s.Hex("#34D399"), s.Hex("#FBBF24")}
	liveColors   = palette{
		wash: s.LightDark(lightPalette.wash, darkPalette.wash), base: s.LightDark(lightPalette.base, darkPalette.base),
		raised: s.Palette.Surface, hover: s.Palette.SurfaceHover,
		chosen: s.LightDark(lightPalette.chosen, darkPalette.chosen), border: s.Palette.Border,
		strong: s.Palette.BorderStrong, text: s.Palette.Text, muted: s.Palette.TextMuted,
		subtle: s.LightDark(lightPalette.subtle, darkPalette.subtle), accent: s.Palette.Accent,
		danger: s.Palette.Danger, success: s.Palette.Success, warning: s.Palette.Warning,
	}
)

func theme(dark bool) *native.Theme {
	p, v := lightPalette, native.LightTheme()
	if dark {
		p, v = darkPalette, native.DarkTheme()
	}
	v.Background = p.wash
	v.Surface = p.raised
	v.SurfaceHover = p.hover
	v.Border = p.border
	v.BorderStrong = p.strong
	v.Text = p.text
	v.TextMuted = p.muted
	v.Accent = p.accent
	v.Danger = p.danger
	v.Success = p.success
	v.Warning = p.warning
	v.Radius = 6
	v.FontSize = 13
	v.Spacing = 4
	return v
}

// Parse each 24px stroke icon once; callers size it for its control.
func svgIcon(shapes string) *native.SVG {
	return native.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	iconPanel         = svgIcon(`<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 3v18"/>`)
	iconPlus          = svgIcon(`<path d="M12 5v14M5 12h14"/>`)
	iconDatabase      = svgIcon(`<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14a9 3 0 0 0 18 0V5M3 12a9 3 0 0 0 18 0"/>`)
	iconGlobe         = svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a15 15 0 0 1 0 18M12 3a15 15 0 0 0 0 18"/>`)
	iconLink          = svgIcon(`<path d="M10 13a5 5 0 0 0 7.1 0l2-2a5 5 0 0 0-7.1-7.1l-1.1 1.1M14 11a5 5 0 0 0-7.1 0l-2 2a5 5 0 0 0 7.1 7.1l1.1-1.1"/>`)
	iconRefresh       = svgIcon(`<path d="M20 11a8 8 0 0 0-14.9-3M4 4v4h4M4 13a8 8 0 0 0 14.9 3M20 20v-4h-4"/>`)
	iconTrash         = svgIcon(`<path d="M3 6h18M8 6V4h8v2M5 6l1 15h12l1-15M10 10v7M14 10v7"/>`)
	iconTheme         = svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 3v18"/>`)
	iconSliders       = svgIcon(`<path d="M21 4h-7M10 4H3M21 12h-9M8 12H3M21 20h-5M12 20H3M14 2v4M8 10v4M16 18v4"/>`)
	iconSquare        = svgIcon(`<rect x="3" y="3" width="18" height="18" rx="3"/>`)
	iconChecked       = svgIcon(`<rect x="3" y="3" width="18" height="18" rx="3"/><path d="m7 12 3 3 7-7"/>`)
	iconFolder        = svgIcon(`<path d="M3 6a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	iconFile          = svgIcon(`<path d="M6 2h8l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM14 2v6h5M8 13h8M8 17h6"/>`)
	iconImage         = svgIcon(`<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.1-3.1a2 2 0 0 0-2.8 0L6 21"/>`)
	iconVideo         = svgIcon(`<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m10 9 5 3-5 3z"/>`)
	iconAudio         = svgIcon(`<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>`)
	iconArchive       = svgIcon(`<rect x="2" y="4" width="20" height="5" rx="1"/><path d="M4 9v9a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9M10 13h4"/>`)
	iconCode          = svgIcon(`<path d="m8 6-6 6 6 6M16 6l6 6-6 6M14 4l-4 16"/>`)
	iconSheet         = svgIcon(`<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18M3 15h18M9 3v18"/>`)
	iconSlides        = svgIcon(`<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>`)
	iconBook          = svgIcon(`<path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/>`)
	iconPDF           = svgIcon(`<path d="M6 2h8l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM14 2v6h5"/><path d="M9 12h2a2 2 0 0 1 0 4H9v-4zm0 4v2"/>`)
	iconWord          = svgIcon(`<path d="M6 2h8l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM14 2v6h5"/><path d="m8 12 1.5 6L12 14l2.5 4L16 12"/>`)
	iconFiles         = svgIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h9a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2Z"/><path d="M20 7v11a2 2 0 0 1-2 2H9"/>`)
	iconPencil        = svgIcon(`<path d="m16 4 4 4-12 12-5 1 1-5zM14 6l4 4"/>`)
	iconDownload      = svgIcon(`<path d="M12 3v12m-4-4 4 4 4-4M4 17v4h16v-4"/>`)
	iconUpload        = svgIcon(`<path d="M12 21V9m-4 4 4-4 4 4M4 7V3h16v4"/>`)
	iconMove          = svgIcon(`<path d="M5 19h14V9M10 14l9-9M12 5h7v7"/>`)
	iconCopy          = svgIcon(`<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`)
	iconPause         = svgIcon(`<path d="M8 5v14M16 5v14"/>`)
	iconPlay          = svgIcon(`<path d="m8 5 11 7-11 7z"/>`)
	iconX             = svgIcon(`<path d="M18 6 6 18M6 6l12 12"/>`)
	iconCheck         = svgIcon(`<path d="m5 12 4 4L19 6"/>`)
	iconAlert         = svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 8v5M12 17h.01"/>`)
	iconClock         = svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`)
	iconSort          = svgIcon(`<path d="M8 4v16m-4-4 4 4 4-4M16 20V4m-4 4 4-4 4 4"/>`)
	iconFolderPlus    = svgIcon(`<path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM12 14h6M15 11v6"/>`)
	iconArrowLeft     = svgIcon(`<path d="M19 12H5m6-6-6 6 6 6"/>`)
	iconCloud         = svgIcon(`<path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z"/>`)
	iconCloudOff      = svgIcon(`<path d="m2 2 20 20M5.782 5.782A7 7 0 0 0 9 19h8.5a4.5 4.5 0 0 0 1.307-.193M21.532 16.5A4.5 4.5 0 0 0 17.5 10h-1.79A7.008 7.008 0 0 0 10 5.07"/>`)
	iconArrowUpCircle = svgIcon(`<circle cx="12" cy="12" r="9"/><path d="m16 12-4-4-4 4M12 16V8"/>`)
)

func icon(svg *native.SVG, tip string, fn func()) native.Element {
	return native.ButtonBase().Label(tip).Tooltip(tip).Style(s.Width(27), s.Height(26), s.Padding(0), s.Radius(6), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Scale(0.95)), native.Animate(&native.Transition{Colors: true, Pose: true, Animation: native.Animation{Duration: 110 * time.Millisecond, Ease: native.EaseOut}})).OnClick(fn).Children(func() {
		native.Icon(svg).Style(s.Width(16), s.Height(16))
	})
}

func popoverMotion(y float32) s.Attr {
	return s.Of(
		s.Enter(s.Opacity(0), s.Scale(0.96), s.Y(y)),
		s.Exit(s.Opacity(0), s.Scale(0.96), s.Y(y)),
		native.Animate(&native.Transition{
			Opacity: true, Pose: true, Flip: true,
			Animation:    native.Animation{Duration: 130 * time.Millisecond, Ease: native.EaseOut},
			ExitDuration: 90 * time.Millisecond, ExitEase: native.EaseOut,
		}),
	)
}
