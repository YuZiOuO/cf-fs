package ui

import (
	"fmt"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) sidebar() {
	toggleTheme := func() { a.dark.Set(!a.dark.Peek()) }
	concurrencyOpen := native.NewSignal(false)
	native.Column().Style(s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		w, bw := float32(232), float32(1)
		if a.sidebarCollapsed.Get() {
			w, bw = 0, 0
		}
		p := liveColors
		return s.Of(s.Width(w), s.Height(s.Fill), s.NoShrink(true), s.Background(p.wash), s.BorderWidth(0, bw, 0, 0), s.BorderColor(p.border))
	}), native.Animate(&native.Transition{Width: true, Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			native.Column().Style(s.Gap(4), s.Padding(8, 8)).Children(func() {
				native.ForStore(a.instances.Get, func(v backend.Instance) string { return v.Tag }, a.instanceRow)
			})
		})
		native.Row().Style(s.Height(40), s.Padding(0, 8), s.Align(s.Center), s.Gap(4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			icon(iconPlus, a.t("Deploy new instance"), func() { a.show("deploy") })
			icon(iconTheme, a.t("Toggle theme"), toggleTheme)
			native.Popover(icon(iconSliders, a.t("Preferences"), func() { concurrencyOpen.Set(!concurrencyOpen.Peek()) }), concurrencyOpen, func(panel native.Element) {
				panel.Style(s.Width(240), s.Padding(12), s.Gap(10), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(4))
				native.Column().Style(s.Gap(6)).Children(func() {
					native.Row().Style(s.Align(s.Center)).Children(func() {
						native.Text(a.t("Max transfers")).Style(s.Grow(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						native.Text(func() string { return fmt.Sprintf("%.0f", a.concurrency.Get()) }).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
					})
					native.StepSlider(a.concurrency, 1, 8, 1).Label(a.t("Max concurrent transfers")).Style(s.Width(s.Fill))
				})
				native.Column().Style(s.Gap(6), s.Padding(10, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
					native.Text(a.t("Download folder")).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					native.ButtonBase().Tooltip(a.downloadDir.Get).Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Background(liveColors.wash), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
						go func() {
							dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Download folder"), Directory: true})
							if err != nil || len(dirs) == 0 || dirs[0] == "" {
								return
							}
							a.winCtx.Post(func() { a.downloadDir.Set(dirs[0]) })
						}()
					}).Children(func() {
						native.Icon(iconFolder).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
						native.Text(a.downloadDir.Get).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted))
					})
				})
			}, native.Placement{Side: native.SideTop, Align: s.Start})
			native.Box().Style(s.Grow(1))
			native.Text(func() string {
				conn := a.connection.Get()
				if a.account.ID != "" {
					return a.account.ID[:min(len(a.account.ID), 8)]
				}
				return a.t(conn)
			}).Style(s.FontSize(11), s.TextColor(liveColors.subtle))
		})
	})
}

func (a *App) instanceRow(inst *native.Store[backend.Instance]) {
	native.Column().ContextMenu(func(m *native.Menu) {
		open := func(kind string) {
			if tag := inst.Peek().Tag; a.selectedInstance.Peek() != tag {
				a.selectedInstance.Set(tag)
				a.path.Set("/")
				a.entries.Set(nil)
				a.selectedFiles.Clear()
				a.loadSelected()
			}
			a.show(kind)
		}
		m.Item(a.t("Access Info")).OnClick(func() { open("access") })
		m.Separator()
		m.Item(a.t("Mounts")).OnClick(func() { open("mounts") })
		m.Item(a.t("Domains & mTLS")).OnClick(func() { open("domains") })
		m.Separator()
		m.Item(a.t("Update instance")).OnClick(func() { open("update") })
		m.Separator()
		m.Item(a.t("Destroy instance")).Danger().OnClick(func() { open("destroy") })
	}).Style(s.Radius(6), s.BorderWidth(1), s.Gap(2), s.Padding(4, 8), s.Dynamic(func() s.Attr {
		chosen := inst.Get().Tag == a.selectedInstance.Get()
		p := liveColors
		bg, border, hover := s.Transparent, s.Transparent, p.hover
		if chosen {
			bg, border, hover = p.chosen, p.strong, p.chosen
		}
		return s.Of(s.Background(bg), s.BorderColor(border), s.Hover(s.Background(hover)))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 120 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.Row().Tooltip(inst.Peek().Tag).Style(s.Padding(4, 0), s.Align(s.Center), s.Justify(s.Start), s.Gap(8)).OnClick(func() {
			a.selectedInstance.Set(inst.Peek().Tag)
			a.path.Set("/")
			a.entries.Set(nil)
			a.selectedFiles.Clear()
			a.loadSelected()
		}).Children(func() {
			native.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					native.Text(func() string { return inst.Get().Tag }).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(13), s.TextColor(s.Palette.Text), s.FontWeight(s.Medium))
					native.Show(func() bool { return inst.Get().WorkerID != "" }, func() {
						native.Text(func() string {
							id := strings.TrimPrefix(inst.Get().WorkerID, "cf-fs-")
							return id[:min(len(id), 7)]
						}).Style(s.NoShrink(true), s.FontSize(10), s.Font("monospace"), s.TextColor(liveColors.subtle))
					})
				})
				native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					native.Show(func() bool { return len(inst.Get().Domains) > 0 }, func() {
						native.ButtonBase().Style(s.Grow(1), s.MinWidth(0), s.Padding(0), s.Justify(s.Start), s.Align(s.Center), s.Gap(4), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Accent))).Tooltip(func() string {
							ds := inst.Get().Domains
							names := make([]string, len(ds))
							for i, d := range ds {
								names[i] = d.Hostname
							}
							return strings.Join(names, "\n")
						}).OnClick(func() {
							if ds := inst.Peek().Domains; len(ds) > 0 {
								if err := mygo.Shell.OpenExternal("https://" + ds[0].Hostname); err != nil {
									a.showError(err.Error())
								}
							}
						}).Children(func() {
							native.Text(func() string {
								if ds := inst.Get().Domains; len(ds) > 0 {
									return ds[0].Hostname
								}
								return ""
							}).Style(s.MinWidth(0), s.MaxLines(1), s.FontSize(11))
							native.Show(func() bool { return len(inst.Get().Domains) > 1 }, func() {
								native.Text(func() string { return fmt.Sprintf("+%d", len(inst.Get().Domains)-1) }).Style(s.NoShrink(true), s.FontSize(10), s.TextColor(liveColors.subtle))
							})
						})
					}, func() {
						native.Box().Style(s.Grow(1))
					})
					native.Text(func() string {
						n := len(inst.Get().Mounts)
						if n == 1 {
							return a.t("1 mount")
						}
						return a.t("%d mounts", n)
					}).Style(s.NoShrink(true), s.FontSize(10), s.TextColor(liveColors.subtle))
				})
			})
		})
		native.Show(func() bool {
			return inst.Get().Tag == a.selectedInstance.Get()
		}, func() {
			native.Row().Style(s.Padding(2, 0, 3, 0), s.Justify(s.Center), s.Gap(3), s.Enter(s.Opacity(0), s.Y(-4)), s.Exit(s.Opacity(0), s.Y(-4)), native.Animate(&native.Transition{Opacity: true, Pose: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
				icon(iconLink, a.t("Access Info"), func() { a.show("access") })
				icon(iconDatabase, a.t("Mounts"), func() { a.show("mounts") })
				icon(iconGlobe, a.t("Domains & mTLS"), func() { a.show("domains") })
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
