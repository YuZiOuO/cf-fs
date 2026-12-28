package ui

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) titlebar() {
	bar := native.Current().TitleBar()
	native.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(float32(38), b.Height)), s.Padding(0, max(float32(12), b.Right+8), 0, max(float32(12), b.Left+8)))
	}), s.Align(s.Center), s.Gap(8), s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		icon(iconPanel, a.t("Toggle sidebar"), func() {
			a.sidebarCollapsed.Set(!a.sidebarCollapsed.Peek())
		}).Style(s.Width(26), s.Height(26))
		native.Dynamic(func() {
			tag := a.selectedInstance.Get()
			curPath := a.path.Get()
			p := liveColors
			native.Row().Style(s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				if tag == "" {
					return
				}
				crumb := []s.Attr{s.FontSize(12), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.Padding(2, 6), s.Radius(5), s.Hover(s.Background(s.Palette.SurfaceHover))}
				native.Button(tag).Style(append(crumb, s.TextColor(p.text))...).OnClick(func() {
					a.path.Set("/")
					a.entries.Set(nil)
					a.selectedFiles.Clear()
					a.loadSelected()
				})
				part := ""
				for _, segment := range strings.FieldsFunc(curPath, func(r rune) bool { return r == '/' }) {
					part += "/" + segment
					dest := part
					native.Text("/").Style(s.TextColor(p.subtle))
					native.Button(segment).Style(append(crumb, s.TextColor(p.muted))...).OnClick(func() {
						a.path.Set(dest)
						a.entries.Set(nil)
						a.selectedFiles.Clear()
						a.loadSelected()
					})
				}
			})
		})
		native.Show(func() bool { return a.latestRelease.Get() != "" }, func() {
			native.ButtonBase().Tooltip(func() string { return a.t("Update available: %s", a.latestRelease.Get()) }).Style(s.Height(24), s.Padding(0, 7), s.Gap(4), s.Radius(6), s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent), s.Hover(s.Background(s.Palette.Accent.Alpha(0.2)))).OnClick(func() {
				if err := mygo.Shell.OpenExternal("https://github.com/YuZiOuO/cf-fs-desktop/releases/latest"); err != nil {
					a.showError(err.Error())
				}
			}).Children(func() {
				native.Icon(iconArrowUpCircle).Style(s.Width(13), s.Height(13))
				native.Text(a.latestRelease.Get).Style(s.FontSize(11), s.FontWeight(s.Medium))
			})
		})
		langLabel := "中"
		if a.lang.Peek() == langZH {
			langLabel = "EN"
		}
		native.Button(langLabel).Tooltip(a.t("Switch language")).Style(s.Height(24), s.Padding(0, 7), s.Radius(6), s.FontSize(11), s.FontWeight(s.Medium), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).OnClick(a.toggleLang)
		native.DynamicOn(a.connection.Get, func(conn string) {
			switch conn {
			case "Connected":
				accountOpen := native.NewSignal(false)
				cloudBtn := icon(iconCloud, a.t("Cloudflare account"), func() { accountOpen.Set(!accountOpen.Peek()) }).Style(s.TextColor(s.Palette.Success))
				native.Popover(cloudBtn, accountOpen, func(panel native.Element) {
					panel.Style(s.Width(220), s.Padding(12), s.Gap(8), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(-4))
					native.Column().Style(s.Gap(2)).Children(func() {
						title := a.account.Name
						if title == "" {
							title = "Cloudflare"
						}
						native.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
						native.Text(a.account.ID).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
					})
					a.actionButton(false, "accounts", a.t("Switch account"), func() {
						accountOpen.Set(false)
						a.loadAccounts(false)
					}, s.Width(s.Fill), s.Height(28), s.FontSize(12))
					a.actionButton(false, "signout", a.t("Log out"), func() {
						a.signOut(func() { accountOpen.Set(false) })
					}, s.Width(s.Fill), s.Height(28), s.FontSize(12), s.TextColor(s.Palette.Danger))
				}, native.Placement{Side: native.SideBottom, Align: s.End})
			case "Connecting":
				native.Spinner().Label(a.t("Connecting")).Tooltip(a.t("Connecting...")).Style(s.Width(14), s.Height(14))
			default:
				icon(iconCloudOff, a.t("Sign in to Cloudflare"), a.signIn)
			}
		})
	})
}
