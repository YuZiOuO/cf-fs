package ui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) transfers() {
	statusStyle := map[string]struct {
		glyph *native.SVG
		tip   string
		color s.Color
	}{
		"active":    {nil, "", s.Palette.Accent},
		"queued":    {iconClock, "Queued", s.Palette.TextMuted},
		"complete":  {iconCheck, "Complete", s.Palette.Success},
		"paused":    {iconPause, "Paused", s.Palette.Warning},
		"cancelled": {iconX, "Cancelled", s.Palette.TextMuted},
		"error":     {iconAlert, "Error", s.Palette.Danger},
	}
	directionIcons := map[string]*native.SVG{"upload": iconUpload, "download": iconDownload}
	summarize := func(items []backend.Transfer) (map[string]int, string) {
		counts := map[string]int{}
		for _, item := range items {
			counts[item.Status]++
		}
		for _, candidate := range []string{"active", "queued", "paused", "error"} {
			if counts[candidate] > 0 {
				return counts, candidate
			}
		}
		return counts, "complete"
	}
	native.Overlay(func() {
		native.Show(func() bool { a.transferRev.Get(); return len(a.tx.List()) > 0 }, func() {
			pill := native.ButtonBase().Label(a.t("Transfers")).Tooltip(a.t("Transfers")).Style(s.Position(s.Absolute), s.Right(18), s.Bottom(16), s.Height(34), s.Padding(0, 10), s.Gap(5), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 3, Blur: 14, Color: s.RGBA(0, 0, 0, 0.13)}), s.FontSize(12), s.Enter(s.Opacity(0), s.Y(10)), s.Exit(s.Opacity(0), s.Y(8)), native.Animate(&native.Transition{Opacity: true, Pose: true, Animation: native.Animation{Duration: 160 * time.Millisecond, Ease: native.EaseOut}, ExitDuration: 110 * time.Millisecond, ExitEase: native.EaseOut})).OnClick(func() { a.pop.Set(!a.pop.Peek()) }).Children(func() {
				native.DynamicOn(a.transferRev.Get, func(_ int) {
					transfers := a.tx.List()
					counts, status := summarize(transfers)
					active, queued := counts["active"], counts["queued"]
					if active > 0 {
						progress, determinate := 0, 0
						var direction string
						for _, t := range transfers {
							if t.Status == "active" {
								direction = t.Direction
								if t.Progress >= 0 {
									progress += t.Progress
									determinate++
								}
							}
						}
						if active > determinate {
							native.Spinner().Label(a.t("Transfer in progress")).Style(s.Size(12))
						}
						native.Icon(cmp.Or(directionIcons[direction], iconDownload)).Style(rowIconStyle, s.TextColor(s.Palette.Accent))
						totalRunning := active + queued
						if determinate == 0 {
							native.Text(fmt.Sprint(totalRunning))
						} else {
							native.Text(fmt.Sprintf("%d%%", progress/determinate))
							if totalRunning > 1 {
								native.Text(fmt.Sprint(totalRunning)).Style(s.TextColor(s.Palette.TextMuted))
							}
						}
						return
					}
					count := len(transfers)
					if status == "queued" || status == "paused" {
						count = counts[status]
					}
					style := statusStyle[status]
					native.Icon(style.glyph).Style(rowIconStyle, s.TextColor(style.color))
					native.Text(fmt.Sprint(count))
				})
			})
			native.Popover(pill, a.pop, func(panel native.Element) {
				transferCard := func(v backend.Transfer, displayName string) {
					style := statusStyle[v.Status]
					native.Column().Style(s.Gap(5), s.Padding(8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
						native.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
							queued := s.When(v.Status == "queued", s.TextColor(s.Palette.TextMuted))
							native.Icon(cmp.Or(directionIcons[v.Direction], iconUpload)).Style(rowIconStyle, s.TextColor(s.Palette.Accent), queued)
							native.Text(displayName).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.TextColor(s.Palette.Text), queued)
							if v.Status == "active" && (v.Progress >= 0 || v.Speed != "") {
								label := v.Speed
								if v.Progress >= 0 && v.Speed != "" {
									label = fmt.Sprintf("%d%% · %s", v.Progress, v.Speed)
								} else if v.Progress >= 0 {
									label = fmt.Sprintf("%d%%", v.Progress)
								}
								native.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							if style.glyph != nil {
								native.Icon(style.glyph).Tooltip(a.t(style.tip)).Style(rowIconStyle, s.TextColor(style.color))
							}
							canPause := v.Direction == "download" && v.Progress >= 0
							if canPause && v.Status == "active" {
								iconButton(iconPause, a.t("Pause"), func() { a.tx.Pause(v.ID) }).Style(s.Size(23, 22))
							}
							if canPause && v.Status == "paused" {
								iconButton(iconPlay, a.t("Resume"), func() { a.tx.Resume(v.ID) }).Style(s.Size(23, 22))
							}
							if v.Status == "error" {
								iconButton(iconRefresh, a.t("Retry"), func() { a.tx.Resume(v.ID) }).Style(s.Size(23, 22))
							}
							if v.Status == "active" || v.Status == "paused" || v.Status == "queued" {
								iconButton(iconX, a.t("Cancel"), func() { a.tx.Cancel(v.ID) }).Style(s.Size(23, 22))
							}
						})
						if v.Status != "queued" {
							val := float64(v.Progress) / 100
							if v.Progress < 0 {
								val = -1
							}
							native.ProgressBar(val).Style(s.Size(s.Fill, 4), s.TextColor(style.color))
						}
					})
				}
				expanded := native.NewSet[string]()
				panel.Style(s.Width(320), s.MaxHeight(380), s.Padding(12), s.Gap(8), popoverPanelStyle, s.Radius(10), popoverMotion(4))
				native.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
					native.Text(a.t("Transfers")).Style(s.Grow(1), s.FontSize(14), s.FontWeight(s.Bold))
					iconButton(iconTrash, a.t("Clear completed"), a.tx.Clear)
				})
				native.ScrollView().Style(s.MaxHeight(320), s.MinHeight(0)).Children(func() {
					native.DynamicOn(a.transferRev.Get, func(_ int) {
						transfers := a.tx.List()
						groups := map[string][]backend.Transfer{}
						for _, t := range transfers {
							if t.Group != "" {
								groups[t.Group] = append(groups[t.Group], t)
							}
						}
						native.Column().Style(s.Gap(8)).Children(func() {
							for _, item := range transfers {
								if item.Group == "" {
									transferCard(item, item.Name)
									continue
								}
								members, ok := groups[item.Group]
								if !ok {
									continue
								}
								delete(groups, item.Group)
								group := item.Group
								counts, status := summarize(members)
								total := len(members)
								if status == "complete" && counts["complete"] < total {
									status = "cancelled"
								}
								sumProgress := counts["complete"] * 100
								for _, m := range members {
									if m.Status == "active" || m.Status == "paused" {
										sumProgress += max(0, m.Progress)
									}
								}
								pct := sumProgress / total
								style := statusStyle[status]
								name, _, _ := strings.Cut(members[0].Name, "/")
								native.Column().Style(s.Gap(6), s.Padding(8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
									native.Row().Style(s.Align(s.Center), s.Gap(5)).OnClick(func() { expanded.Toggle(group) }).Children(func() {
										native.Icon(cmp.Or(directionIcons[members[0].Direction], iconDownload)).Style(rowIconStyle, s.TextColor(s.Palette.Accent), s.When(status == "queued", s.TextColor(s.Palette.TextMuted)))
										native.Icon(iconFolder).Style(s.Size(12), s.TextColor(s.Palette.TextMuted))
										native.Text(name).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
										native.Text(fmt.Sprintf("%d/%d · %d%%", counts["complete"], total, pct)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
										if style.glyph != nil {
											native.Icon(style.glyph).Tooltip(a.t(style.tip)).Style(rowIconStyle, s.TextColor(style.color))
										}
										if counts["error"] > 0 && counts["active"]+counts["queued"] == 0 {
											iconButton(iconRefresh, a.t("Retry"), func() {
												for _, m := range members {
													if m.Status == "error" {
														a.tx.Resume(m.ID)
													}
												}
											}).Style(s.Size(23, 22))
										}
										if counts["active"]+counts["queued"]+counts["paused"] > 0 {
											iconButton(iconX, a.t("Cancel"), func() {
												for _, m := range members {
													a.tx.Cancel(m.ID)
												}
											}).Style(s.Size(23, 22))
										}
									})
									native.ProgressBar(float64(pct)/100).Style(s.Size(s.Fill, 4), s.TextColor(style.color))
									native.Show(func() bool { return expanded.Has(group) }, func() {
										native.Column().Style(s.Gap(4), s.Padding(4, 0, 0, 8)).Children(func() {
											for _, m := range members {
												transferCard(m, strings.TrimPrefix(m.Name, name+"/"))
											}
										})
									})
								})
							}
						})
					})
				})
			}, native.Placement{Side: native.SideTop, Align: s.End, Offset: 8})
		})
	})
}
