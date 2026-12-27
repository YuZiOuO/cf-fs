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
				expanded := native.NewSet[string]()
				panel.Style(s.Width(320), s.MaxHeight(380), s.Padding(12), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(4))
				native.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
					native.Text(a.t("Transfers")).Style(s.Grow(1), s.FontSize(14), s.FontWeight(s.Bold))
					icon(iconTrash, a.t("Clear completed"), func() { a.client.ClearTransfers(); a.refresh() })
				})
				native.ScrollView().Style(s.MaxHeight(320), s.MinHeight(0)).Children(func() {
					native.DynamicOn(a.transferRev.Get, func(_ int) {
						transfers := a.snap().Transfers
						groups := map[string][]backend.Transfer{}
						for _, t := range transfers {
							if t.Group != "" {
								groups[t.Group] = append(groups[t.Group], t)
							}
						}
						native.Column().Style(s.Gap(8)).Children(func() {
							for _, item := range transfers {
								if item.Group == "" {
									a.transferCard(item, item.Name)
									continue
								}
								if members, ok := groups[item.Group]; ok {
									delete(groups, item.Group)
									a.transferGroupCard(item.Group, members, expanded)
								}
							}
						})
					})
				})
			}, native.Placement{Side: native.SideTop, Align: s.End, Offset: 8})
		})
	})
}

func transferColor(status string) s.Color {
	switch status {
	case "complete":
		return s.Palette.Success
	case "paused":
		return s.Palette.Warning
	case "cancelled", "queued":
		return s.Palette.TextMuted
	case "error":
		return s.Palette.Danger
	default:
		return s.Palette.Accent
	}
}

func (a *App) transferStatusIcon(status string) {
	var glyph *native.SVG
	var tip string
	switch status {
	case "queued":
		glyph, tip = iconClock, a.t("Queued")
	case "complete":
		glyph, tip = iconCheck, a.t("Complete")
	case "paused":
		glyph, tip = iconPause, a.t("Paused")
	case "cancelled":
		glyph, tip = iconX, a.t("Cancelled")
	case "error":
		glyph, tip = iconAlert, a.t("Error")
	default:
		return
	}
	native.Icon(glyph).Tooltip(tip).Style(s.Width(14), s.Height(14), s.TextColor(transferColor(status)))
}

func (a *App) transferGroupCard(group string, members []backend.Transfer, expanded *native.Set[string]) {
	done, active, queued, paused, failed, sumProgress := 0, 0, 0, 0, 0, 0
	for _, m := range members {
		switch m.Status {
		case "complete":
			done++
			sumProgress += 100
		case "active":
			active++
			sumProgress += m.Progress
		case "queued":
			queued++
		case "paused":
			paused++
			sumProgress += m.Progress
		case "error":
			failed++
		}
	}
	total := len(members)
	pct := sumProgress / max(1, total)
	status := "complete"
	switch {
	case active > 0:
		status = "active"
	case queued > 0:
		status = "queued"
	case paused > 0:
		status = "paused"
	case failed > 0:
		status = "error"
	case done < total:
		status = "cancelled"
	}
	name, _, _ := strings.Cut(members[0].Name, "/")
	native.Column().Style(s.Gap(6), s.Padding(8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
		native.Row().Style(s.Align(s.Center), s.Gap(5)).OnClick(func() { expanded.Toggle(group) }).Children(func() {
			native.Icon(iconFolder).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
			native.Text(name).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
			native.Text(fmt.Sprintf("%d/%d · %d%%", done, total, pct)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			a.transferStatusIcon(status)
			if active+queued+paused > 0 {
				icon(iconX, a.t("Cancel"), func() {
					for _, m := range members {
						a.client.CancelTransfer(m.ID)
					}
					a.refresh()
				}).Style(s.Width(23), s.Height(22))
			}
		})
		native.ProgressBar(float64(pct)/100).Style(s.Height(4), s.Width(s.Fill), s.TextColor(transferColor(status)))
		native.Show(func() bool { return expanded.Has(group) }, func() {
			native.Column().Style(s.Gap(4), s.Padding(4, 0, 0, 8)).Children(func() {
				for _, m := range members {
					a.transferCard(m, strings.TrimPrefix(m.Name, name+"/"))
				}
			})
		})
	})
}

func (a *App) transferCard(v backend.Transfer, displayName string) {
	native.Column().Style(s.Gap(5), s.Padding(8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
		native.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
			glyph := iconUpload
			if v.Direction == "download" {
				glyph = iconDownload
			}
			iconColor, textColor := s.Palette.Accent, s.Palette.Text
			if v.Status == "queued" {
				iconColor, textColor = s.Palette.TextMuted, s.Palette.TextMuted
			}
			native.Icon(glyph).Style(s.Width(14), s.Height(14), s.TextColor(iconColor))
			native.Text(displayName).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.TextColor(textColor))
			if v.Status == "active" && (!v.Indeterminate || v.Speed != "") {
				label := v.Speed
				if !v.Indeterminate && v.Speed != "" {
					label = fmt.Sprintf("%d%% · %s", v.Progress, v.Speed)
				} else if !v.Indeterminate {
					label = fmt.Sprintf("%d%%", v.Progress)
				}
				native.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			a.transferStatusIcon(v.Status)
			if v.CanPause && v.Status == "active" {
				icon(iconPause, a.t("Pause"), func() { a.client.PauseTransfer(v.ID); a.refresh() }).Style(s.Width(23), s.Height(22))
			}
			if v.CanPause && v.Status == "paused" {
				icon(iconPlay, a.t("Resume"), func() { a.resumeTransfer(v.ID); a.refresh() }).Style(s.Width(23), s.Height(22))
			}
			if v.Status == "active" || v.Status == "paused" || v.Status == "queued" {
				icon(iconX, a.t("Cancel"), func() { a.client.CancelTransfer(v.ID); a.refresh() }).Style(s.Width(23), s.Height(22))
			}
		})
		if v.Status != "queued" {
			val := float64(v.Progress) / 100
			if v.Status == "active" && v.Indeterminate {
				val = -1
			}
			native.ProgressBar(val).Style(s.Height(4), s.Width(s.Fill), s.TextColor(transferColor(v.Status)))
		}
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
