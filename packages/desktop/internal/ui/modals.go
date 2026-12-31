package ui

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
	"github.com/samber/lo"
)

func (a *App) modalFooter(dismiss string, margin float32, actions func()) {
	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(margin, 0, 0, 0)).Children(func() {
		native.Button(a.t(dismiss)).OnClick(func() { a.setModal(nil) })
		if actions != nil {
			actions()
		}
	})
}

func (a *App) modals() {
	native.DialogFor(a.modal, func(spec *modalState, panel native.Element) {
		var width float32 = 400
		switch spec.kind {
		case modalMounts:
			width = 480
		case modalDomains:
			width = 500
		case modalAccess:
			width = 420
		case modalDestroy:
			width = 360
		}
		panel.Style(s.Width(width), s.MaxHeight(580), s.Overflow(s.Scroll), s.Padding(20), s.Gap(12), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Enter(s.Opacity(0), s.Scale(0.97), s.Y(6)), s.Exit(s.Opacity(0), s.Scale(0.98), s.Y(4)), native.Animate(&native.Transition{Colors: true, Opacity: true, Pose: true, Animation: native.Animation{Duration: 150 * time.Millisecond, Ease: native.EaseOut}, ExitDuration: 100 * time.Millisecond, ExitEase: native.EaseOut}))
		switch spec.kind {
		case modalAccounts:
			a.accountsModal(spec.accounts)
		case modalMounts:
			a.mountsModal()
		case modalDomains:
			a.domainsModal()
		case modalAccess:
			a.accessModal()
		case modalDestroy:
			a.destroyModal()
		case modalShare:
			a.shareModal(spec.targets)
		case modalShares:
			a.sharesModal()
		case modalDeploy:
			a.instanceModal(false)
		case modalUpdate:
			a.instanceModal(true)
		case modalCopy:
			a.copyMoveModal(true, spec.targets)
		case modalMove:
			a.copyMoveModal(false, spec.targets)
		}
		native.Show(func() bool { return a.modalErr.Get() != "" }, func() {
			native.Row().Style(s.Padding(8, 10), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Danger.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.3))).Children(func() {
				native.Icon(iconAlert).Style(rowIconStyle, s.NoShrink(true), s.TextColor(s.Palette.Danger))
				native.Text(a.modalErr.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(s.Palette.Danger))
			})
		})
	})
}

func (a *App) modalTitle(title, subtitle string) {
	native.Text(title).Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
	if subtitle != "" {
		native.Text(subtitle).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	}
}

func (a *App) modalField(label string, optional bool, value *native.Signal[string], password bool) native.Element {
	var input native.Element
	native.Column().Style(s.Gap(5)).Children(func() {
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.Text(a.t(label)).Style(sectionLabelStyle)
			if optional {
				native.Text(a.t("Optional")).Style(s.FontSize(10), s.TextColor(colorSubtle))
			}
		})
		input = native.TextInput(value).Password(password).Style(s.Size(s.Fill, 32), s.FontSize(12), s.BorderColor(s.Palette.Border), s.Background(colorBase))
	})
	return input
}

func (a *App) copyMoveModal(copyOp bool, targets []backend.File) {
	instID := a.selectedInstance.Peek()
	ids := lo.Map(targets, func(f backend.File, _ int) string { return f.Path })
	title, action, key, run := a.t("Move Items"), a.t("Move"), "move", a.client.Move
	if copyOp {
		title, action, key, run = a.t("Copy Items"), a.t("Copy"), "copy", a.client.Copy
	}
	a.modalTitle(title, a.t("Select a destination folder for %d item(s).", len(ids)))

	dest := native.NewSignal("/")
	expanded := native.NewSet("/")
	var mu sync.Mutex
	children := map[string][]string{}
	tree := native.NewAsyncFunc(func() []string {
		keys := expanded.Keys()
		slices.Sort(keys)
		return keys
	}, func(ctx context.Context, dirs []string) (map[string][]string, error) {
		for _, dir := range dirs {
			mu.Lock()
			_, ok := children[dir]
			mu.Unlock()
			if ok || instID == "" {
				continue
			}
			entries, err := a.client.ListDir(ctx, instID, dir)
			if err != nil {
				continue
			}
			var sub []string
			for _, f := range entries {
				if f.Dir && f.Path != "/" {
					sub = append(sub, f.Path)
				}
			}
			slices.Sort(sub)
			mu.Lock()
			children[dir] = sub
			mu.Unlock()
		}
		mu.Lock()
		snap := maps.Clone(children)
		mu.Unlock()
		return snap, nil
	}, slices.Equal)

	native.Tree([]string{"/"}, func(dir string) string { return dir }, func(dir string) []string {
		dirs, loaded := tree.Get()[dir]
		if !loaded {
			return []string{}
		}
		if len(dirs) == 0 {
			return nil
		}
		return dirs
	}, func(dir string, _ native.TreeRow) {
		label := path.Base(dir)
		if inst := native.Untrack(a.activeInstance); dir == "/" && inst.Tag != "" {
			label = inst.Tag
		}
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			selected := s.When(func() bool { return dest.Get() == dir }, s.TextColor(s.Palette.AccentText))
			native.Icon(iconFolder).Style(rowIconStyle, s.TextColor(s.Palette.Accent), selected)
			native.Text(label).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text), selected)
		})
	}).Select(dest).Expanded(expanded).RowHeight(30).Style(s.Size(s.Fill, 240), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(colorBase))

	a.modalFooter("Cancel", 8, func() {
		a.actionButton(true, key, action, func() {
			target := cmp.Or(dest.Peek(), "/")
			a.runTask(key, func() error { return run(instID, ids, target) }, func() {
				a.selectedFiles.Clear()
				a.reload()
				a.winCtx.After(450*time.Millisecond, func() { a.setModal(nil) })
			})
		})
	})
}

func (a *App) accountsModal(accounts []backend.Account) {
	a.modalTitle(a.t("Select Account"), a.t("Choose a Cloudflare account to use."))
	for _, acc := range accounts {
		native.Button("").Label(acc.Name).Disabled(func() bool { return a.busy.Has("select:" + acc.ID) }).Style(s.Width(s.Fill), s.Padding(10), s.Justify(s.Start), s.Background(colorBase), s.BorderColor(s.Palette.Border)).OnClick(func() { a.selectAccount(acc) }).Children(func() {
			native.Column().Style(s.Gap(3), s.Align(s.Start)).Children(func() {
				native.Text(acc.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				native.Text(acc.ID).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	}
}

func (a *App) instanceModal(update bool) {
	inst := native.Untrack(a.activeInstance)
	if update {
		target := a.client.Version
		upToDate := target != "" && inst.Version == target
		a.modalTitle(a.t("Update “%s”", inst.Tag), "")
		badgeColor, badgeText, action := s.Palette.Accent, a.t("Version %s -> %s", inst.Version, target), a.t("Upgrade")
		if upToDate {
			badgeColor, badgeText, action = s.Palette.Success, a.t("Version %s (up to date)", inst.Version), a.t("Redeploy")
		}
		native.Row().Style(s.Padding(8, 10), s.Radius(6), s.Background(badgeColor.Alpha(0.1))).Children(func() { native.Text(badgeText).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(badgeColor)) })
		a.modalFooter("Close", 8, func() {
			a.actionButton(!upToDate, "update", action, func() {
				var updated backend.Instance
				a.runTask("update", func() error {
					var err error
					updated, err = a.client.Deploy(inst.Tag, "", "")
					return err
				}, func() {
					a.instances.Update(func(list *[]backend.Instance) {
						for i, v := range *list {
							if v.Tag == inst.Tag {
								(*list)[i].URL, (*list)[i].WorkerID, (*list)[i].Version = updated.URL, updated.WorkerID, updated.Version
								return
							}
						}
					})
					a.winCtx.After(450*time.Millisecond, func() { a.setModal(nil) })
				})
			})
		})
		return
	}
	tag, user, password := native.NewSignal(""), native.NewSignal(""), native.NewSignal("")
	a.modalTitle(a.t("Deploy New Instance"), "")
	a.modalField("TAG", false, tag, false)
	a.modalField("USERNAME", true, user, false)
	a.modalField("PASSWORD", true, password, true)
	a.modalFooter("Cancel", 8, func() {
		a.actionButton(true, "deploy", a.t("Deploy"), func() {
			tagValue, userValue, passwordValue := strings.TrimSpace(tag.Peek()), strings.TrimSpace(user.Peek()), password.Peek()
			if (userValue == "") != (passwordValue == "") {
				a.showError(a.t("Enter both username and password"))
				return
			}
			if tagValue == "" {
				a.showError(a.t("Tag is required"))
				return
			}
			var deployed backend.Instance
			a.runTask("deploy", func() error {
				var err error
				deployed, err = a.client.Deploy(tagValue, userValue, passwordValue)
				return err
			}, func() {
				a.instances.Update(func(list *[]backend.Instance) {
					*list = append(slices.DeleteFunc(*list, func(v backend.Instance) bool { return v.Tag == deployed.Tag }), deployed)
				})
				a.switchInstance(deployed.Tag)
				a.winCtx.After(450*time.Millisecond, func() { a.setModal(nil) })
			})
		})
	})
}

func (a *App) mountsModal() {
	inst := native.Untrack(a.activeInstance)
	a.modalTitle(a.t("Mounts"), a.t("Connect storage to this instance."))
	native.Text(a.t("CONNECTED STORAGE")).Style(sectionLabelStyle)
	native.Dynamic(func() {
		inst := a.activeInstance()
		if len(inst.Mounts) == 0 {
			native.Text(a.t("No mounts yet")).Style(s.FontSize(12), s.TextColor(colorSubtle))
			return
		}
		native.Column().Style(s.Gap(1), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Dividers(s.Rule{Width: 1, Color: s.Palette.Border}).Children(func() {
			for _, mount := range inst.Mounts {
				var c s.Color
				switch strings.ToUpper(mount.Kind) {
				case "R2":
					c = s.Hex("#F38020")
				case "S3":
					c = s.Hex("#0D9488")
				case "AZURE":
					c = s.Hex("#0078D4")
				}
				native.Row().Style(s.Padding(8, 10), s.Align(s.Center), s.Gap(8)).Children(func() {
					native.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							native.Text(mount.Path).Style(s.FontSize(12), s.Font("monospace"), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
							native.Text(mount.Kind).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(c), s.Padding(1, 5), s.Radius(6), s.Background(c.Alpha(0.12)))
						})
						if target := cmp.Or(mount.Bucket, mount.Container); target != "" {
							native.Text(target).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						}
					})
					a.actionButton(false, "unmount:"+mount.Path, a.t("Unmount"), func() {
						instID := a.selectedInstance.Peek()
						a.runTask("unmount:"+mount.Path, func() error { return a.client.Unmount(instID, mount.Path) }, a.reload)
					}, s.FontSize(11), s.TextColor(s.Palette.Danger))
				})
			}
		})
	})
	kind := native.NewSignal("R2")
	mountPath, name := native.NewSignal(""), native.NewSignal("")
	endpoint, bucket := native.NewSignal(""), native.NewSignal("")
	accessID, secret := native.NewSignal(""), native.NewSignal("")
	region, container, connStr := native.NewSignal(""), native.NewSignal(""), native.NewSignal("")
	native.Column().Style(s.Gap(8), s.Margin(4, 0, 0, 0), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		native.Row().Style(s.Align(s.Center)).Children(func() {
			native.Text(a.t("ADD MOUNT")).Style(s.Grow(1), sectionLabelStyle)
			native.Row().Style(s.Gap(4)).Children(func() {
				for _, choice := range []string{"R2", "S3", "Azure"} {
					selected := func() bool { return kind.Get() == choice }
					native.Button(a.t(choice)).OnClick(func() { kind.Set(choice) }).Style(
						s.Height(24), s.Padding(0, 10), s.Radius(6), s.FontSize(11), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.FontWeight(s.Medium), s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.When(selected, s.TextColor(s.Palette.Text), s.Background(colorChosen), s.Hover(s.Background(colorChosen)), s.BorderColor(s.Palette.BorderStrong), s.FontWeight(s.Bold)),
					)
				}
			})
		})
		native.Dynamic(func() {
			switch kind.Get() {
			case "R2":
				native.Row().Style(s.Gap(8)).Children(func() {
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("MOUNT PATH", false, mountPath, false) })
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("BUCKET NAME", true, name, false) })
				})
			case "S3":
				native.Row().Style(s.Gap(8)).Children(func() {
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("MOUNT PATH", false, mountPath, false) })
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("BUCKET", false, bucket, false) })
				})
				native.Row().Style(s.Gap(8)).Children(func() {
					native.Column().Style(s.Grow(2), s.MinWidth(0)).Children(func() {
						a.modalField("ENDPOINT", false, endpoint, false).OnFocusLeave(func() {
							if v := strings.TrimSpace(endpoint.Peek()); v != "" && !strings.Contains(v, "://") {
								endpoint.Set("https://" + v)
							}
						})
					})
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("REGION", true, region, false) })
				})
				native.Row().Style(s.Gap(8)).Children(func() {
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("ACCESS KEY ID", false, accessID, false) })
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("ACCESS KEY SECRET", false, secret, true) })
				})
			case "Azure":
				native.Row().Style(s.Gap(8)).Children(func() {
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("MOUNT PATH", false, mountPath, false) })
					native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("CONTAINER", false, container, false) })
				})
				a.modalField("CONNECTION STRING", false, connStr, true)
			}
		})
	})
	a.modalFooter("Close", 0, func() {
		a.actionButton(true, "mount", a.t("Mount"), func() {
			m := backend.Mount{Path: strings.TrimSpace(mountPath.Peek()), Kind: kind.Peek(), Name: strings.TrimSpace(name.Peek()), Endpoint: strings.TrimSpace(endpoint.Peek()), Bucket: strings.TrimSpace(bucket.Peek()), Container: strings.TrimSpace(container.Peek()), AccessKeyID: accessID.Peek(), AccessKeySecret: secret.Peek(), Region: strings.TrimSpace(region.Peek()), ConnectionString: strings.TrimSpace(connStr.Peek())}
			if m.Path == "" {
				a.showError(a.t("Mount path is required"))
				return
			}
			switch m.Kind {
			case "R2":
				m.Bucket = inst.WorkerID + "-" + cmp.Or(m.Name, "default")
			case "S3":
				if m.Endpoint == "" || m.Bucket == "" {
					a.showError(a.t("Enter endpoint and bucket"))
					return
				}
			case "Azure":
				if m.Container == "" || m.ConnectionString == "" {
					a.showError(a.t("Enter container and connection string"))
					return
				}
			}
			instID := a.selectedInstance.Peek()
			a.runTask("mount", func() error { return a.client.Mount(instID, m) }, func() {
				a.reload()
				a.winCtx.After(450*time.Millisecond, func() { a.setModal(nil) })
			})
		})
	})
}

func (a *App) domainsModal() {
	a.modalTitle(a.t("Domains & mTLS"), a.t("Custom domains and client certificates."))
	reloadInstances := func(key string, change func() error) {
		var list []backend.Instance
		a.runTask(key, func() error {
			if err := change(); err != nil {
				return err
			}
			var err error
			list, err = a.client.ListInstances()
			return err
		}, func() { a.setInstances(list) })
	}
	host := native.NewSignal("")
	native.Text(a.t("ATTACH DOMAIN")).Style(sectionLabelStyle, s.Margin(8, 0, 0, 0))
	native.Row().Style(s.Gap(8)).Children(func() {
		native.TextInput(host).Style(s.Grow(1), s.Height(32))
		a.actionButton(true, "attach", a.t("Attach"), func() {
			instID, hostname := a.selectedInstance.Peek(), host.Peek()
			reloadInstances("attach", func() error { return a.client.AttachDomain(instID, hostname) })
			host.Set("")
		})
	})
	native.Text(a.t("ATTACHED DOMAINS")).Style(sectionLabelStyle, s.Margin(8, 0, 0, 0))
	native.Dynamic(func() {
		inst := a.activeInstance()
		if len(inst.Domains) == 0 {
			native.Text(a.t("No custom domains attached")).Style(s.FontSize(12), s.TextColor(colorSubtle))
		}
		for _, d := range inst.Domains {
			certs := native.NewAsync(func() string { return d }, func(ctx context.Context, hostname string) ([]backend.Certificate, error) {
				list, err := a.client.ListCertificates(ctx, hostname)
				if errors.Is(err, backend.ErrUnauthorized) {
					a.winCtx.Post(func() { a.handleRemoteError(err) })
				}
				return list, err
			})
			native.Column().Style(s.Padding(10), s.Gap(7), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					native.Icon(iconGlobe).Style(s.Size(16), s.TextColor(s.Palette.TextMuted))
					native.Text(d).Style(s.Grow(1), s.FontSize(12), s.TextColor(s.Palette.Text))
					a.actionButton(false, "issue:"+d, a.t("Issue .pfx"), func() {
						a.runTask("issue:"+d, func() error {
							data, err := a.client.IssueCertificate(d)
							if err != nil {
								return err
							}
							local, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("Save certificate"), DefaultPath: d + ".pfx", Filters: []mygo.FileFilter{{Name: a.t("PFX certificate"), Extensions: []string{"pfx"}}}})
							if err != nil || local == "" {
								return err
							}
							return os.WriteFile(local, data, 0600)
						}, func() { native.Refresh(certs) })
					}, s.FontSize(11))
					a.actionButton(false, "detach:"+d, a.t("Detach"), func() {
						reloadInstances("detach:"+d, func() error { return a.client.DetachDomain(d) })
					}, s.FontSize(11), s.TextColor(s.Palette.Danger))
				})
				native.Errored(func(err error, _ func()) {
					native.Text(err.Error()).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
				}, func() {
					native.Dynamic(func() {
						for _, c := range certs.Get() {
							native.Row().Style(s.Padding(3, 0), s.Align(s.Center), s.Gap(6)).Children(func() {
								native.Text(c.ID).Style(s.Grow(1), s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted))
								native.Text(a.t("Expires %s", c.ExpiresOn)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								a.actionButton(false, "revoke:"+c.ID, a.t("Revoke"), func() {
									a.runTask("revoke:"+c.ID, func() error {
										return a.client.RevokeCertificate(d, c.ID)
									}, func() { native.Refresh(certs) })
								}, s.FontSize(11), s.TextColor(s.Palette.Danger))
							})
						}
					})
				})
			})
		}
	})
	a.modalFooter("Close", 8, nil)
}

func (a *App) accessModal() {
	inst := native.Untrack(a.activeInstance)
	a.modalTitle(a.t("Access Info"), a.t("The URL below can also be used directly as a WebDAV address."))
	url := cmp.Or(inst.URL, "https://"+inst.WorkerID+".workers.dev")
	copyLine := func(label, value string) {
		key := "copy:" + label
		native.Row().Style(s.Padding(8, 10), s.Align(s.Center), s.Gap(8)).Children(func() {
			native.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				native.Text(a.t(label)).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(colorSubtle))
				native.Text(value).Style(s.FontSize(12), s.Font("monospace"), s.TextColor(s.Palette.Text), s.MaxLines(1))
			})
			native.ButtonBase().Label(a.t("Copy")).Tooltip(a.t("Copy")).Style(s.Size(26), s.Padding(0), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover)), s.TextColor(s.Palette.TextMuted),
				s.When(func() bool { return a.done.Has(key) }, s.TextColor(s.Palette.Success))).OnClick(func() {
				a.winCtx.WriteClipboardThen(value, func(err error) {
					if err != nil {
						a.showError(err.Error())
						return
					}
					a.done.Add(key)
					a.winCtx.After(1200*time.Millisecond, func() { a.done.Delete(key) })
				})
			}).Children(func() {
				native.Icon(func() *native.SVG {
					if a.done.Has(key) {
						return iconCheck
					}
					return iconCopy
				}).Style(rowIconStyle)
			})
		})
	}
	native.Column().Style(s.Gap(1), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Dividers(s.Rule{Width: 1, Color: s.Palette.Border}).Children(func() {
		copyLine("WORKER ID", inst.WorkerID)
		copyLine("WORKER URL", url)
		if len(inst.Domains) > 0 {
			copyLine("CUSTOM DOMAIN", "https://"+inst.Domains[0])
		}
	})
	user := native.NewSignal(inst.Username)
	password := native.NewSignal("")
	native.Column().Style(s.Gap(8), s.Margin(4, 0, 0, 0), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		native.Text(a.t("UPDATE CREDENTIALS")).Style(sectionLabelStyle)
		native.Row().Style(s.Gap(8)).Children(func() {
			native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("USERNAME", false, user, false) })
			native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.modalField("PASSWORD", false, password, true) })
		})
	})
	a.modalFooter("Close", 4, func() {
		a.actionButton(true, "creds", a.t("Save"), func() {
			userValue, passwordValue := strings.TrimSpace(user.Peek()), password.Peek()
			if userValue == "" || passwordValue == "" {
				a.showError(a.t("Enter both username and password"))
				return
			}
			var updated backend.Instance
			a.runTask("creds", func() error {
				var err error
				updated, err = a.client.Deploy(inst.Tag, userValue, passwordValue)
				return err
			}, func() {
				a.instances.Update(func(list *[]backend.Instance) {
					for i, v := range *list {
						if v.Tag == inst.Tag {
							(*list)[i].URL, (*list)[i].WorkerID, (*list)[i].Version, (*list)[i].Username = updated.URL, updated.WorkerID, updated.Version, userValue
							return
						}
					}
				})
				password.Set("")
			})
		})
	})
}

func (a *App) sharesModal() {
	inst := native.Untrack(a.activeInstance)
	a.modalTitle(a.t("Active Shares"), a.t("Read-only share links expire automatically."))
	shares := native.NewAsync(func() string { return inst.Tag }, func(ctx context.Context, tag string) ([]backend.Share, error) { return a.client.ListShares(ctx, tag) })
	native.Errored(func(err error, _ func()) {
		native.Text(err.Error()).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
	}, func() {
		native.Loading(func() { native.Text(a.t("Loading...")).Style(s.FontSize(11), s.TextColor(colorSubtle)) }, func() {
			native.Dynamic(func() {
				list := shares.Get()
				if len(list) == 0 {
					native.Text(a.t("No active shares")).Style(s.FontSize(11), s.TextColor(colorSubtle))
					return
				}
				native.Column().Style(s.Gap(6)).Children(func() {
					for _, item := range list {
						native.Column().Style(s.Padding(8), s.Radius(6), s.Background(s.Palette.Background), s.Gap(2)).Children(func() {
							native.Text(strings.Join(item.Paths, ", ")).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.Text), s.MaxLines(2))
							native.Text(a.t("Expires %s", item.Exp.Local().Format("2006-01-02 15:04"))).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						})
					}
				})
			})
		})
	})
	a.modalFooter("Close", 8, nil)
}

func (a *App) destroyModal() {
	inst := native.Untrack(a.activeInstance)
	confirm := native.NewSignal("")
	a.modalTitle(a.t("Destroy Instance"), a.t("This permanently removes the instance and its files."))
	native.Text(a.t("Destroy “%s”?", inst.Tag)).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
	native.TextInput(confirm).Placeholder(inst.Tag).Style(s.Size(s.Fill, 32), s.FontSize(12), s.BorderColor(s.Palette.Border), s.Background(colorBase))
	a.modalFooter("Cancel", 8, func() {
		native.PrimaryButton("").Disabled(func() bool { return confirm.Get() != inst.Tag || a.busy.Has("destroy") }).Style(s.Gap(6), s.Background(s.Palette.Danger)).OnClick(func() {
			a.runTask("destroy", func() error { return a.client.Destroy(inst.Tag) }, func() {
				a.instances.Update(func(list *[]backend.Instance) {
					*list = slices.DeleteFunc(*list, func(v backend.Instance) bool { return v.Tag == inst.Tag })
				})
				if a.selectedInstance.Peek() == inst.Tag {
					tag := ""
					if next := a.instances.Peek(); len(next) > 0 {
						tag = next[0].Tag
					}
					a.switchInstance(tag)
				} else {
					a.reload()
				}
				a.winCtx.After(450*time.Millisecond, func() { a.setModal(nil) })
			})
		}).Children(func() {
			native.Show(func() bool { return a.busy.Has("destroy") }, func() { native.Spinner().Style(s.Size(12), s.TextColor(s.Palette.AccentText)) })
			native.Text(a.t("Destroy"))
		})
	})
}

func (a *App) shareModal(targets []backend.File) {
	if len(targets) == 0 {
		a.modalTitle(a.t("Share"), a.t("No files selected"))
		a.modalFooter("Close", 8, nil)
		return
	}
	subtitle := targets[0].Path
	if len(targets) > 1 {
		subtitle = a.t("%d items", len(targets))
	}
	a.modalTitle(a.t("Share"), subtitle)
	native.Text(a.t("Read-only link. Cannot be revoked before expiration; deleting a file removes it from the share.")).Style(s.FontSize(11), s.TextColor(colorSubtle))
	expires := native.NewSignal("1h")
	customVal := native.NewSignal("2")
	customUnit := native.NewSignal("h")
	link, expiresAt := native.NewSignal(""), native.NewSignal("")
	pills := func(value *native.Signal[string], choices ...string) {
		for _, choice := range choices {
			selected := func() bool { return value.Get() == choice }
			native.Button(a.t(choice)).OnClick(func() { value.Set(choice) }).Style(
				s.When(selected, s.Background(colorChosen), s.BorderColor(s.Palette.BorderStrong), s.FontWeight(s.Bold)),
			)
		}
	}
	native.Text(a.t("EXPIRES")).Style(sectionLabelStyle)
	native.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() { pills(expires, "15m", "1h", "1d", "7d", "Custom") })
	native.Show(func() bool { return expires.Get() == "Custom" }, func() {
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.TextInput(customVal).Style(s.Size(72, 30), s.FontSize(12), s.BorderColor(s.Palette.Border), s.Background(colorBase))
			native.Row().Style(s.Gap(4)).Children(func() { pills(customUnit, "m", "h", "d") })
		})
	})
	native.Show(func() bool { return link.Get() != "" }, func() {
		native.Text(a.t("SHARE LINK")).Style(sectionLabelStyle, s.Margin(8, 0, 0, 0))
		native.Row().Style(s.Align(s.Center), s.Gap(6), s.Padding(8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
			native.Text(link.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.Text), s.MaxLines(2))
			native.Show(func() bool { return a.done.Has("copy:share") }, func() {
				iconButton(iconCheck, a.t("Copied"), func() {}).Style(s.Size(24), s.TextColor(s.Palette.Success), s.Background(s.Palette.Success.Alpha(0.15)), s.Hover(s.Background(s.Palette.Success.Alpha(0.15))))
			}, func() {
				iconButton(iconCopy, a.t("Copy link"), func() {
					a.winCtx.WriteClipboardThen(link.Peek(), func(err error) {
						if err != nil {
							a.showError(err.Error())
							return
						}
						a.done.Add("copy:share")
						a.winCtx.After(1200*time.Millisecond, func() { a.done.Delete("copy:share") })
					})
				}).Style(s.Size(24))
			})
		})
		native.Text(expiresAt.Get).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	})
	ttls := map[string]int{"15m": 15 * 60, "1h": 60 * 60, "1d": 24 * 60 * 60, "7d": 7 * 24 * 60 * 60}
	a.modalFooter("Close", 8, func() {
		a.actionButton(true, "share", a.t("Create link"), func() {
			inst := native.Untrack(a.activeInstance)
			var url, exp string
			a.runTask("share", func() error {
				choice := expires.Peek()
				ttl := ttls[choice]
				if choice == "Custom" {
					n, err := strconv.Atoi(strings.TrimSpace(customVal.Peek()))
					if err != nil || n <= 0 {
						return errors.New(a.t("Enter a positive duration"))
					}
					ttl = n * map[string]int{"m": 60, "h": 3600, "d": 86400}[customUnit.Peek()]
					if ttl > 30*86400 {
						return errors.New(a.t("Maximum expiration is 30 days"))
					}
				}
				var err error
				url, err = a.client.CreateShare(inst, targets, ttl)
				if err != nil {
					return err
				}
				exp = a.t("Expires %s", time.Now().Add(time.Duration(ttl)*time.Second).Format("2006-01-02 15:04"))
				return nil
			}, func() {
				link.Set(url)
				expiresAt.Set(exp)
				a.winCtx.WriteClipboardThen(url, func(err error) {
					if err == nil {
						a.done.Add("copy:share")
						a.winCtx.After(1200*time.Millisecond, func() { a.done.Delete("copy:share") })
					}
				})
			})
		})
	})
}
