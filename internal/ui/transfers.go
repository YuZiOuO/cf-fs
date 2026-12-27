package ui

import (
	"fmt"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) transfers() {
	native.Overlay(func() {
		native.Show(func() bool { a.rev.Get(); return len(a.snap().Transfers) > 0 }, func() {
			pill := native.ButtonBase().Label(a.t("Transfers")).Tooltip(a.t("Transfers")).Style(s.Position(s.Absolute), s.Right(18), s.Bottom(16), s.Height(34), s.Padding(0, 10), s.Gap(5), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 3, Blur: 14, Color: s.RGBA(0, 0, 0, 0.13)}), s.FontSize(12), s.Enter(s.Opacity(0), s.Y(10)), s.Exit(s.Opacity(0), s.Y(8)), native.Animate(&native.Transition{Opacity: true, Pose: true, Animation: native.Animation{Duration: 160 * time.Millisecond, Ease: native.EaseOut}, ExitDuration: 110 * time.Millisecond, ExitEase: native.EaseOut})).OnClick(func() { a.pop.Set(!a.pop.Peek()) }).Children(func() {
				native.DynamicOn(a.transferRev.Get, func(_ int) {
					transfers := a.snap().Transfers
					active, queued, paused, progress, determinate := 0, 0, 0, 0, 0
					indeterminate, failed := false, false
					direction := "download"
					for _, t := range transfers {
						switch t.Status {
						case "active":
							active++
							direction = t.Direction
							if t.Indeterminate {
								indeterminate = true
							} else {
								progress += t.Progress
								determinate++
							}
						case "queued":
							queued++
						case "paused":
							paused++
						case "error":
							failed = true
						}
					}
					if active > 0 {
						if indeterminate {
							native.Spinner().Label(a.t("Transfer in progress")).Style(s.Width(12), s.Height(12))
						}
						glyph := iconDownload
						if direction == "upload" {
							glyph = iconUpload
						}
						native.Icon(glyph).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
						totalRunning := active + queued
						if indeterminate && determinate == 0 {
							native.Text(fmt.Sprint(totalRunning))
						} else {
							native.Text(fmt.Sprintf("%d%%", progress/determinate))
							if totalRunning > 1 {
								native.Text(fmt.Sprint(totalRunning)).Style(s.TextColor(s.Palette.TextMuted))
							}
						}
						return
					}
					if queued > 0 {
						native.Icon(iconClock).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
						native.Text(fmt.Sprint(queued))
						return
					}
					if paused > 0 {
						native.Icon(iconPause).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Warning))
						native.Text(fmt.Sprint(paused))
						return
					}
					glyph, color := iconCheck, s.Palette.Success
					if failed {
						glyph, color = iconAlert, s.Palette.Danger
					}
					native.Icon(glyph).Style(s.Width(14), s.Height(14), s.TextColor(color))
					native.Text(fmt.Sprint(len(transfers)))
				})
			})
			native.Popover(pill, a.pop, func(panel native.Element) {
				panel.Style(s.Width(320), s.MaxHeight(380), s.Padding(12), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(4))
				native.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
					native.Text(a.t("Transfers")).Style(s.Grow(1), s.FontSize(14), s.FontWeight(s.Bold))
					icon(iconTrash, a.t("Clear completed"), func() { a.client.ClearTransfers(); a.refresh() })
				})
				native.ScrollView().Style(s.MaxHeight(320), s.MinHeight(0)).Children(func() {
					native.Column().Style(s.Gap(8)).Children(func() {
						native.ForStore(func() []backend.Transfer { a.transferRev.Get(); return a.snap().Transfers }, func(t backend.Transfer) string { return t.ID }, a.transferRow)
					})
				})
			}, native.Placement{Side: native.SideTop, Align: s.End, Offset: 8})
		})
	})
}

func (a *App) transferRow(t *native.Store[backend.Transfer]) {
	native.Column().Style(s.Gap(5), s.Padding(8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
		native.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
			glyph := iconUpload
			if t.Peek().Direction == "download" {
				glyph = iconDownload
			}
			native.Icon(glyph).Style(s.Width(14), s.Height(14), s.Dynamic(func() s.Attr {
				if t.Get().Status == "queued" {
					return s.TextColor(s.Palette.TextMuted)
				}
				return s.TextColor(s.Palette.Accent)
			}))
			native.Text(func() string { return t.Get().Name }).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.Dynamic(func() s.Attr {
				if t.Get().Status == "queued" {
					return s.TextColor(s.Palette.TextMuted)
				}
				return s.TextColor(s.Palette.Text)
			}))
			native.Show(func() bool { v := t.Get(); return v.Status == "active" && (!v.Indeterminate || v.Speed != "") }, func() {
				native.Text(func() string {
					v := t.Get()
					switch {
					case !v.Indeterminate && v.Speed != "":
						return fmt.Sprintf("%d%% · %s", v.Progress, v.Speed)
					case !v.Indeterminate:
						return fmt.Sprintf("%d%%", v.Progress)
					default:
						return v.Speed
					}
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			for _, status := range []struct {
				name  string
				glyph *native.SVG
				color s.Color
				tip   string
			}{
				{"queued", iconClock, s.Palette.TextMuted, a.t("Queued")},
				{"complete", iconCheck, s.Palette.Success, a.t("Complete")},
				{"paused", iconPause, s.Palette.Warning, a.t("Paused")},
				{"cancelled", iconX, s.Palette.TextMuted, a.t("Cancelled")},
				{"error", iconAlert, s.Palette.Danger, a.t("Error")},
			} {
				v := status
				native.Show(func() bool { return t.Get().Status == v.name }, func() {
					native.Icon(v.glyph).Tooltip(v.tip).Style(s.Width(14), s.Height(14), s.TextColor(v.color))
				})
			}
			native.Show(func() bool { v := t.Get(); return v.CanPause && v.Status == "active" }, func() {
				icon(iconPause, a.t("Pause"), func() { a.client.PauseTransfer(t.Peek().ID); a.refresh() }).Style(s.Width(23), s.Height(22))
			})
			native.Show(func() bool { v := t.Get(); return v.CanPause && v.Status == "paused" }, func() {
				icon(iconPlay, a.t("Resume"), func() { a.resumeTransfer(t.Peek().ID); a.refresh() }).Style(s.Width(23), s.Height(22))
			})
			native.Show(func() bool { v := t.Get(); return v.Status == "active" || v.Status == "paused" || v.Status == "queued" }, func() {
				icon(iconX, a.t("Cancel"), func() { a.client.CancelTransfer(t.Peek().ID); a.refresh() }).Style(s.Width(23), s.Height(22))
			})
		})
		native.Show(func() bool { return t.Get().Status != "queued" }, func() {
			native.ProgressBar(func() float64 {
				v := t.Get()
				if v.Status == "active" && v.Indeterminate {
					return -1
				}
				return float64(v.Progress) / 100
			}).Style(s.Height(4), s.Width(s.Fill), s.Dynamic(func() s.Attr {
				switch t.Get().Status {
				case "complete":
					return s.TextColor(s.Palette.Success)
				case "paused":
					return s.TextColor(s.Palette.Warning)
				case "cancelled":
					return s.TextColor(s.Palette.TextMuted)
				case "error":
					return s.TextColor(s.Palette.Danger)
				default:
					return s.TextColor(s.Palette.Accent)
				}
			}))
		})
	})
}

func (a *App) resumeTransfer(id string) {
	go func() {
		last := time.Time{}
		err := a.client.ResumeTransfer(id, func() {
			if time.Since(last) > 100*time.Millisecond {
				last = time.Now()
				mygo.RunOnMain(a.refresh)
			}
		})
		mygo.RunOnMain(func() {
			status := a.client.TransferStatus(id)
			if err != nil && status == "error" {
				a.handleRemoteError(err)
			}
			a.refresh()
		})
	}()
}
