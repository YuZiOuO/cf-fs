package ui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) titlebar() {
	bar := native.Current().TitleBar()
	native.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(float32(38), b.Height)), s.Padding(0, max(float32(12), b.Right+8), 0, max(float32(12), b.Left+8)))
	}), s.Align(s.Center), s.Gap(8), s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), colorTransition).Children(func() {
		iconButton(iconPanel, a.t("Toggle sidebar"), func() { a.sidebarCollapsed.Set(!a.sidebarCollapsed.Peek()) }).Style(s.Size(26))
		native.Dynamic(func() {
			tag := a.selectedInstance.Get()
			curPath := a.path.Get()
			native.Row().Style(s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				if tag == "" {
					return
				}
				crumb := s.Of(s.FontSize(12), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.Padding(2, 6), s.Radius(5), s.Hover(s.Background(s.Palette.SurfaceHover)))
				native.Button(tag).Style(crumb, s.TextColor(s.Palette.Text)).OnClick(func() { a.navigate("/") })
				part := ""
				for _, segment := range strings.FieldsFunc(curPath, func(r rune) bool { return r == '/' }) {
					part += "/" + segment
					dest := part
					native.Text("/").Style(s.TextColor(colorSubtle))
					native.Button(segment).Style(crumb, s.TextColor(s.Palette.TextMuted)).OnClick(func() { a.navigate(dest) })
				}
			})
		})
		native.Show(func() bool { return a.latestRelease.Get() != "" }, func() {
			native.ButtonBase().Tooltip(func() string { return a.t("Update available: %s", a.latestRelease.Get()) }).Style(s.Height(24), s.Padding(0, 7), s.Gap(4), s.Radius(6), s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent), s.Hover(s.Background(s.Palette.Accent.Alpha(0.2)))).OnClick(func() {
				if err := mygo.Shell.OpenExternal("https://github.com/YuZiOuO/cf-fs-desktop/releases/latest"); err != nil {
					a.showError(err.Error())
				}
			}).Children(func() {
				native.Icon(iconArrowUpCircle).Style(s.Size(13))
				native.Text(a.latestRelease.Get).Style(s.FontSize(11), s.FontWeight(s.Medium))
			})
		})
		langLabel, nextLang := "中", "zh"
		if a.lang.Peek() == "zh" {
			langLabel, nextLang = "EN", "en"
		}
		native.Button(langLabel).Tooltip(a.t("Switch language")).Style(s.Height(24), s.Padding(0, 7), s.Radius(6), s.FontSize(11), s.FontWeight(s.Medium), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).OnClick(func() { a.lang.Set(nextLang) })
		native.DynamicOn(a.auth.Get, func(st authState) {
			switch st.status {
			case authConnected:
				accountOpen := native.NewSignal(false)
				cloudBtn := iconButton(iconCloud, a.t("Cloudflare account"), func() { accountOpen.Set(!accountOpen.Peek()) }).Style(s.TextColor(s.Palette.Success))
				native.Popover(cloudBtn, accountOpen, func(panel native.Element) {
					panel.Style(s.Width(220), s.Padding(12), s.Gap(8), popoverPanelStyle, popoverMotion(-4))
					native.Column().Style(s.Gap(2)).Children(func() {
						native.Text(cmp.Or(st.account.Name, "Cloudflare")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
						native.Text(st.account.ID).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
					})
					a.actionButton(false, "accounts", a.t("Switch account"), func() {
						accountOpen.Set(false)
						a.loadAccounts(false)
					}, s.Size(s.Fill, 28), s.FontSize(12))
					a.actionButton(false, "signout", a.t("Log out"), func() { a.signOut(func() { accountOpen.Set(false) }) }, s.Size(s.Fill, 28), s.FontSize(12), s.TextColor(s.Palette.Danger))
				}, native.Placement{Side: native.SideBottom, Align: s.End})
			case authConnecting:
				native.Spinner().Label(a.t("Connecting")).Tooltip(a.t("Connecting...")).Style(rowIconStyle)
			default:
				iconButton(iconCloudOff, a.t("Sign in to Cloudflare"), a.signIn)
			}
		})
	})
}

func (a *App) sidebar() {
	instanceRow := func(inst *native.Store[backend.Instance]) {
		chosen := func() bool { return inst.Get().Tag == a.selectedInstance.Get() }
		native.Column().ContextMenu(func(m *native.Menu) {
			open := func(kind modalKind) {
				if tag := inst.Peek().Tag; a.selectedInstance.Peek() != tag {
					a.switchInstance(tag)
				}
				a.setModal(&modalState{kind: kind})
			}
			m.Item(a.t("Access Info")).OnClick(func() { open(modalAccess) })
			m.Separator()
			m.Item(a.t("Mounts")).OnClick(func() { open(modalMounts) })
			m.Item(a.t("Domains & mTLS")).OnClick(func() { open(modalDomains) })
			m.Separator()
			m.Item(a.t("Update instance")).OnClick(func() { open(modalUpdate) })
			m.Separator()
			m.Item(a.t("Destroy instance")).Danger().OnClick(func() { open(modalDestroy) })
		}).Style(s.Radius(6), s.BorderWidth(1), s.Gap(2), s.Padding(4, 8), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.When(chosen, s.Background(colorChosen), s.BorderColor(s.Palette.BorderStrong), s.Hover(s.Background(colorChosen))), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 120 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
			native.Row().Tooltip(inst.Peek().Tag).Style(s.Padding(4, 0), s.Align(s.Center), s.Justify(s.Start), s.Gap(8)).OnClick(func() { a.switchInstance(inst.Peek().Tag) }).Children(func() {
				native.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Text(func() string { return inst.Get().Tag }).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(13), s.TextColor(s.Palette.Text), s.FontWeight(s.Medium))
						native.Show(func() bool { return inst.Get().WorkerID != "" }, func() {
							native.Text(func() string {
								id := strings.TrimPrefix(inst.Get().WorkerID, "cf-fs-")
								return id[:min(len(id), 7)]
							}).Style(s.NoShrink(true), s.FontSize(10), s.Font("monospace"), s.TextColor(colorSubtle))
						})
					})
					native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Show(func() bool { return len(inst.Get().Domains) > 0 }, func() {
							native.ButtonBase().Style(s.Grow(1), s.MinWidth(0), s.Padding(0), s.Justify(s.Start), s.Align(s.Center), s.Gap(4), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Accent))).Tooltip(func() string {
								return strings.Join(inst.Get().Domains, "\n")
							}).OnClick(func() {
								if ds := inst.Peek().Domains; len(ds) > 0 {
									if err := mygo.Shell.OpenExternal("https://" + ds[0]); err != nil {
										a.showError(err.Error())
									}
								}
							}).Children(func() {
								native.Text(func() string {
									if ds := inst.Get().Domains; len(ds) > 0 {
										return ds[0]
									}
									return ""
								}).Style(s.MinWidth(0), s.MaxLines(1), s.FontSize(11))
								native.Show(func() bool { return len(inst.Get().Domains) > 1 }, func() {
									native.Text(func() string { return fmt.Sprintf("+%d", len(inst.Get().Domains)-1) }).Style(s.NoShrink(true), s.FontSize(10), s.TextColor(colorSubtle))
								})
							})
						}, func() { native.Box().Style(s.Grow(1)) })
						native.Text(func() string {
							n := len(inst.Get().Mounts)
							if n == 1 {
								return a.t("1 mount")
							}
							return a.t("%d mounts", n)
						}).Style(s.NoShrink(true), s.FontSize(10), s.TextColor(colorSubtle))
					})
				})
			})
			native.Show(chosen, func() {
				native.Row().Style(s.Padding(2, 0, 3, 0), s.Justify(s.Center), s.Gap(3), s.Enter(s.Opacity(0), s.Y(-4)), s.Exit(s.Opacity(0), s.Y(-4)), native.Animate(&native.Transition{Opacity: true, Pose: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
					iconButton(iconLink, a.t("Access Info"), func() { a.setModal(&modalState{kind: modalAccess}) })
					iconButton(iconDatabase, a.t("Mounts"), func() { a.setModal(&modalState{kind: modalMounts}) })
					iconButton(iconGlobe, a.t("Domains & mTLS"), func() { a.setModal(&modalState{kind: modalDomains}) })
					native.Box().Style(s.Position(s.Relative)).Children(func() {
						iconButton(iconArrowUpCircle, a.t("Update instance"), func() { a.setModal(&modalState{kind: modalUpdate}) })
						native.Show(func() bool { return a.client.Version != "" && inst.Get().Version != a.client.Version }, func() {
							native.Box().Style(s.Position(s.Absolute), s.Top(-1), s.Right(1), s.Size(6), s.Radius(3), s.Background(s.Palette.Accent))
						})
					})
					iconButton(iconTrash, a.t("Destroy instance"), func() { a.setModal(&modalState{kind: modalDestroy}) }).Style(s.TextColor(s.Palette.Danger))
				})
			})
		})
	}
	concurrencyOpen := native.NewSignal(false)
	native.Column().Style(s.Overflow(s.Clip), s.Size(232, s.Fill), s.NoShrink(true), s.Background(s.Palette.Background),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
		s.When(a.sidebarCollapsed, s.Width(0), s.BorderWidth(0)), native.Animate(&native.Transition{Width: true, Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			native.Column().Style(s.Gap(4), s.Padding(8)).Children(func() {
				native.ForStore(a.instances.Get, func(v backend.Instance) string { return v.Tag }, instanceRow)
			})
		})
		native.Row().Style(s.Height(40), s.Padding(0, 8), s.Align(s.Center), s.Gap(4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			iconButton(iconPlus, a.t("Deploy new instance"), func() { a.setModal(&modalState{kind: modalDeploy}) })
			iconButton(iconTheme, a.t("Toggle theme"), func() { a.dark.Set(!a.dark.Peek()) })
			native.Popover(iconButton(iconSliders, a.t("Preferences"), func() { concurrencyOpen.Set(!concurrencyOpen.Peek()) }), concurrencyOpen, func(panel native.Element) {
				panel.Style(s.Width(240), s.Padding(12), s.Gap(10), popoverPanelStyle, popoverMotion(4))
				native.Column().Style(s.Gap(6)).Children(func() {
					native.Row().Style(s.Align(s.Center)).Children(func() {
						native.Text(a.t("Max transfers")).Style(s.Grow(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						native.Textf("%.0f", a.concurrency).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
					})
					native.StepSlider(a.concurrency, 1, 8, 1).Label(a.t("Max concurrent transfers")).Style(s.Width(s.Fill))
				})
				native.Column().Style(s.Gap(6), s.Padding(10, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
					native.Text(a.t("Download folder")).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					native.ButtonBase().Tooltip(a.downloadDir.Get).Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
						go func() {
							dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Download folder"), Directory: true})
							if err != nil || len(dirs) == 0 || dirs[0] == "" {
								return
							}
							a.winCtx.Post(func() { a.downloadDir.Set(dirs[0]) })
						}()
					}).Children(func() {
						native.Icon(iconFolder).Style(s.Size(13), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
						native.Text(a.downloadDir.Get).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted))
					})
				})
			}, native.Placement{Side: native.SideTop, Align: s.Start})
			native.Box().Style(s.Grow(1))
			native.Text(func() string {
				st := a.auth.Get()
				if st.account.ID != "" {
					return st.account.ID[:min(len(st.account.ID), 8)]
				}
				switch st.status {
				case authConnecting:
					return a.t("Connecting")
				case authConnected:
					return a.t("Connected")
				default:
					return a.t("Sign in")
				}
			}).Style(s.FontSize(11), s.TextColor(colorSubtle))
		})
	})
}
