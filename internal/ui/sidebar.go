package ui

import (
	"fmt"
	"math"
	"time"

	"cf-fs-desktop/internal/backend"

	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) sidebar() {
	toggleTheme := func() {
		if a.theme == lightTheme {
			a.theme = darkTheme
		} else {
			a.theme = lightTheme
		}
		a.refresh()
		native.Current().SetTheme(theme(a.theme))
	}
	concurrencyOpen := native.NewSignal(false)
	concurrencyButton := func(place native.Placement) {
		btn := icon(iconSliders, a.t("Max concurrent transfers"), func() { concurrencyOpen.Set(!concurrencyOpen.Peek()) })
		native.Popover(btn, concurrencyOpen, func(panel native.Element) {
			panel.Style(s.Width(200), s.Padding(12), s.Gap(8), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(4))
			native.Row().Style(s.Align(s.Center)).Children(func() {
				native.Text(a.t("Max transfers")).Style(s.Grow(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				native.Text(func() string { return fmt.Sprintf("%d", int(math.Round(a.concurrency.Get()))) }).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
			})
			native.StepSlider(a.concurrency, 1, 8, 1).Label(a.t("Max concurrent transfers")).Style(s.Width(s.Fill))
		}, place)
	}
	native.Column().Style(s.Dynamic(func() s.Attr {
		a.rev.Get()
		w := float32(232)
		if a.sidebarCollapsed {
			w = 50
		}
		p := colors(a.theme)
		return s.Of(s.Width(w), s.Height(s.Fill), s.NoShrink(true), s.Background(p.wash), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.border))
	}), native.Animate(&native.Transition{Width: true, Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			native.Column().Style(s.Gap(4), s.Padding(8, 8)).Children(func() {
				native.ForStore(func() []backend.Instance { a.rev.Get(); return a.instances }, func(v backend.Instance) string { return v.Tag }, a.instanceRow)
			})
		})
		native.Show(func() bool { a.rev.Get(); return a.sidebarCollapsed }, func() {
			native.Column().Style(s.Padding(6, 0), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				icon(iconPlus, a.t("Deploy new instance"), func() { a.show("deploy") })
				icon(iconTheme, a.t("Toggle theme"), toggleTheme)
				concurrencyButton(native.Placement{Side: native.SideRight, Align: s.End})
			})
		}, func() {
			native.Row().Style(s.Height(40), s.Padding(0, 8), s.Align(s.Center), s.Gap(4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				icon(iconPlus, a.t("Deploy new instance"), func() { a.show("deploy") })
				icon(iconTheme, a.t("Toggle theme"), toggleTheme)
				concurrencyButton(native.Placement{Side: native.SideTop, Align: s.Start})
				native.Box().Style(s.Grow(1))
				native.Text(func() string {
					a.rev.Get()
					if a.account.ID != "" {
						if len(a.account.ID) > 8 {
							return a.account.ID[:8]
						}
						return a.account.ID
					}
					return a.t(a.connection)
				}).Style(s.FontSize(11), s.TextColor(liveColors.subtle))
			})
		})
	})
}

func (a *App) instanceRow(inst *native.Store[backend.Instance]) {
	native.Column().Style(s.Radius(6), s.BorderWidth(1), s.Gap(2), s.Dynamic(func() s.Attr {
		a.rev.Get()
		chosen := inst.Get().Tag == a.selectedInstance
		p := colors(a.theme)
		bg, border, hover := s.Transparent, s.Transparent, p.hover
		if chosen {
			bg, border, hover = p.chosen, p.strong, p.chosen
		}
		padding := float32(8)
		if a.sidebarCollapsed {
			padding = 0
		}
		return s.Of(s.Background(bg), s.BorderColor(border), s.Hover(s.Background(hover)), s.Padding(4, padding))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 120 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.Row().Tooltip(inst.Peek().Tag).Style(s.Height(36), s.Align(s.Center), s.Gap(8), s.Dynamic(func() s.Attr {
			a.rev.Get()
			if a.sidebarCollapsed {
				return s.Justify(s.Center)
			}
			return s.Justify(s.Start)
		})).OnClick(func() {
			a.selectedInstance, a.path, a.entries, a.selectedFiles = inst.Peek().Tag, "/", nil, nil
			a.refresh()
			a.loadSelected()
		}).Children(func() {
			native.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(s.Hex("#25A99A")))
			native.Show(func() bool { a.rev.Get(); return !a.sidebarCollapsed }, func() {
				native.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
					native.Text(func() string { return inst.Get().Tag }).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.FontWeight(s.Medium))
					native.Text(func() string {
						v := inst.Get()
						if len(v.Domains) > 0 {
							return v.Domains[0].Hostname
						}
						if len(v.Mounts) == 1 {
							return a.t("1 mount")
						}
						return a.t("%d mounts", len(v.Mounts))
					}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		native.Show(func() bool {
			a.rev.Get()
			return inst.Get().Tag == a.selectedInstance && !a.sidebarCollapsed
		}, func() {
			native.Row().Style(s.Padding(2, 0, 3, 0), s.Justify(s.Center), s.Gap(3), s.Enter(s.Opacity(0), s.Y(-4)), s.Exit(s.Opacity(0), s.Y(-4)), native.Animate(&native.Transition{Opacity: true, Pose: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
				icon(iconDatabase, a.t("Mounts"), func() { a.show("mounts") })
				icon(iconGlobe, a.t("Domains & mTLS"), func() { a.show("domains") })
				icon(iconLink, a.t("Access Info"), func() { a.show("access") })
				native.Box().Style(s.Position(s.Relative)).Children(func() {
					icon(iconArrowUpCircle, a.t("Update instance"), func() { a.show("update") })
					native.Show(func() bool { return a.client.Version != "" && inst.Get().Version != a.client.Version }, func() {
						native.Box().Style(s.Position(s.Absolute), s.Top(-1), s.Right(1), s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent))
					})
				})
				icon(iconTrash, a.t("Destroy instance"), func() { a.show("destroy") }).Style(s.TextColor(s.Palette.Danger))
			})
		})
	})
}
