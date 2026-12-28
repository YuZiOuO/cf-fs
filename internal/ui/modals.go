package ui

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	native "github.com/egoist/mygo/ui"
)

func (a *App) modals() {
	native.DialogFor(a.modal, func(kind string, panel native.Element) {
		p := liveColors
		width := float32(400)
		switch kind {
		case "mounts":
			width = 480
		case "domains":
			width = 500
		case "access":
			width = 420
		case "destroy":
			width = 360
		}
		panel.Style(s.Width(width), s.MaxHeight(580), s.Overflow(s.Scroll), s.Padding(20), s.Gap(12), s.Radius(10), s.Background(p.raised), s.BorderWidth(1), s.BorderColor(p.border), s.Enter(s.Opacity(0), s.Scale(0.97), s.Y(6)), s.Exit(s.Opacity(0), s.Scale(0.98), s.Y(4)), native.Animate(&native.Transition{Colors: true, Opacity: true, Pose: true, Animation: native.Animation{Duration: 150 * time.Millisecond, Ease: native.EaseOut}, ExitDuration: 100 * time.Millisecond, ExitEase: native.EaseOut}))
		switch kind {
		case "accounts":
			a.accountsModal(p)
		case "deploy", "update":
			a.instanceModal(kind == "update", p)
		case "mounts":
			a.mountsModal(p)
		case "domains":
			a.domainsModal(p)
		case "access":
			a.accessModal(p)
		case "destroy":
			a.destroyModal(p)
		case "copy", "move":
			a.copyMoveModal(p, kind == "copy")
		case "share":
			a.shareModal(p)
		case "shares":
			a.sharesModal(p)
		}
		native.Show(func() bool { return a.modalErr.Get() != "" }, func() {
			native.Row().Style(s.Padding(8, 10), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Danger.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.3))).Children(func() {
				native.Icon(iconAlert).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(s.Palette.Danger))
				native.Text(a.modalErr.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(s.Palette.Danger))
			})
		})
	})
}

func (a *App) modalTitle(title, subtitle string, p palette) {
	native.Text(title).Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(p.text))
	if subtitle != "" {
		native.Text(subtitle).Style(s.FontSize(12), s.TextColor(p.muted))
	}
}

func (a *App) field(label string, optional bool, value *native.Signal[string], p palette, password bool) native.Element {
	var input native.Element
	native.Column().Style(s.Gap(5)).Children(func() {
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.Text(a.t(label)).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted))
			if optional {
				native.Text(a.t("Optional")).Style(s.FontSize(10), s.TextColor(p.subtle))
			}
		})
		input = native.TextInput(value).Password(password).Style(s.Height(32), s.Width(s.Fill), s.FontSize(12), s.BorderColor(p.border), s.Background(p.base))
	})
	return input
}

func (a *App) copyMoveModal(p palette, copyOp bool) {
	instID := a.selectedInstance.Peek()
	ids := make([]string, len(a.modalTargets))
	for i, f := range a.modalTargets {
		ids[i] = f.Path
	}
	title, action, key := a.t("Move Items"), a.t("Move"), "move"
	if copyOp {
		title, action, key = a.t("Copy Items"), a.t("Copy"), "copy"
	}
	a.modalTitle(title, a.t("Select a destination folder for %d item(s).", len(ids)), p)

	dest := native.NewSignal("/")
	expanded := native.NewSet("/")
	treeRev := native.NewSignal(0)
	children := map[string][]string{}
	loading := map[string]bool{}
	loadDir := func(dir string) {
		if instID == "" || loading[dir] {
			return
		}
		if _, ok := children[dir]; ok {
			return
		}
		loading[dir] = true
		go func() {
			entries, _ := a.client.ListDir(instID, dir)
			var dirs []string
			for _, f := range entries {
				if f.Dir && f.Path != "/" {
					dirs = append(dirs, f.Path)
				}
			}
			slices.Sort(dirs)
			a.winCtx.Post(func() {
				delete(loading, dir)
				children[dir] = dirs
				treeRev.Update(func(n int) int { return n + 1 })
			})
		}()
	}
	loadDir("/")
	native.Effect(func() {
		for _, dir := range expanded.Keys() {
			loadDir(dir)
		}
	})

	native.Tree([]string{"/"}, func(dir string) string { return dir }, func(dir string) []string {
		treeRev.Get()
		dirs, loaded := children[dir]
		if !loaded {
			return []string{}
		}
		if len(dirs) == 0 {
			return nil
		}
		return dirs
	}, func(dir string, _ native.TreeRow) {
		label := path.Base(dir)
		if dir == "/" {
			if inst, ok := a.instance(); ok {
				label = inst.Tag
			} else {
				label = "/"
			}
		}
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.Icon(iconFolder).Style(s.Width(14), s.Height(14), s.Dynamic(func() s.Attr {
				if dest.Get() == dir {
					return s.TextColor(s.Palette.AccentText)
				}
				return s.TextColor(s.Palette.Accent)
			}))
			native.Text(label).Style(s.FontSize(12), s.MaxLines(1), s.Dynamic(func() s.Attr {
				if dest.Get() == dir {
					return s.TextColor(s.Palette.AccentText)
				}
				return s.TextColor(s.Palette.Text)
			}))
		})
	}).Select(dest).Expanded(expanded).RowHeight(30).Style(s.Width(s.Fill), s.Height(240), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border), s.Background(p.base))

	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Cancel")).OnClick(func() { a.show("") })
		a.actionButton(true, key, action, func() {
			target := dest.Peek()
			if target == "" {
				target = "/"
			}
			a.run(key, func() error {
				if copyOp {
					return a.client.Copy(instID, ids, target)
				}
				return a.client.Move(instID, ids, target)
			}, func() {
				a.selectedFiles.Clear()
				a.loadSelected()
				time.AfterFunc(450*time.Millisecond, func() { a.winCtx.Post(func() { a.show("") }) })
			})
		})
	})
}

func (a *App) accountsModal(p palette) {
	a.modalTitle(a.t("Select Account"), a.t("Choose a Cloudflare account to use."), p)
	for _, account := range a.accounts {
		acc := account
		native.Button("").Label(acc.Name).Disabled(func() bool { return a.busy.Has("select:" + acc.ID) }).Style(s.Width(s.Fill), s.Padding(10), s.Justify(s.Start), s.Background(p.base), s.BorderColor(p.border)).OnClick(func() {
			a.selectAccount(acc)
		}).Children(func() {
			native.Column().Style(s.Gap(3), s.Align(s.Start)).Children(func() {
				native.Text(acc.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(p.text))
				native.Text(acc.ID).Style(s.FontSize(11), s.TextColor(p.muted))
			})
		})
	}
}

func (a *App) instanceModal(update bool, p palette) {
	inst, _ := a.instance()
	if update {
		target := a.client.Version
		upToDate := target != "" && inst.Version == target
		a.modalTitle(a.t("Update “%s”", inst.Tag), "", p)
		badgeColor, badgeText := p.accent, a.t("Version %s -> %s", inst.Version, target)
		if upToDate {
			badgeColor, badgeText = p.success, a.t("Version %s (up to date)", inst.Version)
		}
		native.Row().Style(s.Padding(8, 10), s.Radius(6), s.Background(badgeColor.Alpha(0.1))).Children(func() {
			native.Text(badgeText).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(badgeColor))
		})
		action := a.t("Upgrade")
		if upToDate {
			action = a.t("Redeploy")
		}
		native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
			native.Button(a.t("Close")).OnClick(func() { a.show("") })
			a.actionButton(!upToDate, "update", action, func() {
				var updated backend.Instance
				a.run("update", func() error {
					var err error
					updated, err = a.client.Deploy(inst.Tag, "", "")
					return err
				}, func() {
					next := slices.Clone(a.instances.Peek())
					for i := range next {
						if next[i].Tag == inst.Tag {
							next[i].URL, next[i].WorkerID, next[i].Version = updated.URL, updated.WorkerID, updated.Version
							break
						}
					}
					a.instances.Set(next)
					time.AfterFunc(450*time.Millisecond, func() { a.winCtx.Post(func() { a.show("") }) })
				})
			})
		})
		return
	}
	tag := native.NewSignal("")
	user := native.NewSignal("")
	password := native.NewSignal("")
	a.modalTitle(a.t("Deploy New Instance"), "", p)
	a.field("TAG", false, tag, p, false)
	a.field("USERNAME", true, user, p, false)
	a.field("PASSWORD", true, password, p, true)
	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Cancel")).OnClick(func() { a.show("") })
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
			a.run("deploy", func() error {
				var err error
				deployed, err = a.client.Deploy(tagValue, userValue, passwordValue)
				return err
			}, func() {
				next := slices.DeleteFunc(slices.Clone(a.instances.Peek()), func(v backend.Instance) bool { return v.Tag == deployed.Tag })
				a.instances.Set(append(next, deployed))
				a.selectedInstance.Set(deployed.Tag)
				a.path.Set("/")
				a.entries.Set(nil)
				a.selectedFiles.Clear()
				a.loadSelected()
				time.AfterFunc(450*time.Millisecond, func() { a.winCtx.Post(func() { a.show("") }) })
			})
		})
	})
}

func (a *App) mountsModal(p palette) {
	inst, _ := a.instance()
	a.modalTitle(a.t("Mounts"), a.t("Connect R2 or S3 storage to this instance."), p)
	native.Text(a.t("CONNECTED STORAGE")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted))
	native.Dynamic(func() {
		tag := a.selectedInstance.Get()
		var inst backend.Instance
		for _, v := range a.instances.Get() {
			if v.Tag == tag {
				inst = v
				break
			}
		}
		if len(inst.Mounts) == 0 {
			native.Text(a.t("No mounts yet")).Style(s.FontSize(12), s.TextColor(p.subtle))
			return
		}
		native.Column().Style(s.Radius(8), s.Background(p.wash), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
			for i, m := range inst.Mounts {
				mount := m
				rowStyle := []s.Attr{s.Padding(8, 10), s.Align(s.Center), s.Gap(8)}
				if i > 0 {
					rowStyle = append(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.border))
				}
				c := s.Hex("#0D9488")
				if strings.EqualFold(mount.Kind, "R2") {
					c = s.Hex("#F38020")
				}
				native.Row().Style(rowStyle...).Children(func() {
					native.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							native.Text(mount.Path).Style(s.FontSize(12), s.Font("monospace"), s.FontWeight(s.Medium), s.TextColor(p.text))
							native.Text(mount.Kind).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(c), s.Padding(1, 5), s.Radius(6), s.Background(c.Alpha(0.12)))
						})
						if mount.Bucket != "" {
							native.Text(mount.Bucket).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(p.muted), s.MaxLines(1))
						}
					})
					a.actionButton(false, "unmount:"+mount.Path, a.t("Unmount"), func() {
						instID := a.selectedInstance.Peek()
						a.run("unmount:"+mount.Path, func() error {
							return a.client.Unmount(instID, mount.Path)
						}, a.loadSelected)
					}, s.FontSize(11), s.TextColor(p.danger))
				})
			}
		})
	})
	kind := native.NewSignal("R2")
	mountPath := native.NewSignal("")
	name := native.NewSignal("")
	endpoint := native.NewSignal("")
	bucket := native.NewSignal("")
	accessID := native.NewSignal("")
	secret := native.NewSignal("")
	region := native.NewSignal("")
	native.Column().Style(s.Gap(8), s.Margin(4, 0, 0, 0), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.border)).Children(func() {
		native.Row().Style(s.Align(s.Center)).Children(func() {
			native.Text(a.t("ADD MOUNT")).Style(s.Grow(1), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted))
			native.Row().Style(s.Gap(4)).Children(func() {
				native.DynamicOn(kind.Get, func(current string) {
					for _, label := range []string{"R2", "S3"} {
						background, border, text, weight := s.Transparent, s.Transparent, liveColors.muted, s.Medium
						hover := s.Palette.SurfaceHover
						if current == label {
							background, border, text, weight = liveColors.chosen, liveColors.strong, liveColors.text, s.Bold
							hover = liveColors.chosen
						}
						native.Button(label).Style(s.Height(24), s.Padding(0, 10), s.Radius(6), s.FontSize(11), s.BorderWidth(1), s.BorderColor(border), s.Background(background), s.TextColor(text), s.FontWeight(weight), s.Hover(s.Background(hover))).OnClick(func() { kind.Set(label) })
					}
				})
			})
		})
		native.Show(func() bool { return kind.Get() == "R2" }, func() {
			native.Row().Style(s.Gap(8)).Children(func() {
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("MOUNT PATH", false, mountPath, p, false) })
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("BUCKET NAME", true, name, p, false) })
			})
		}, func() {
			native.Row().Style(s.Gap(8)).Children(func() {
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("MOUNT PATH", false, mountPath, p, false) })
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("BUCKET", false, bucket, p, false) })
			})
			native.Row().Style(s.Gap(8)).Children(func() {
				native.Column().Style(s.Grow(2), s.MinWidth(0)).Children(func() {
					a.field("ENDPOINT", false, endpoint, p, false).OnFocusLeave(func() {
						if v := strings.TrimSpace(endpoint.Peek()); v != "" && !strings.Contains(v, "://") {
							endpoint.Set("https://" + v)
						}
					})
				})
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("REGION", true, region, p, false) })
			})
			native.Row().Style(s.Gap(8)).Children(func() {
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("ACCESS KEY ID", false, accessID, p, false) })
				native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("ACCESS KEY SECRET", false, secret, p, true) })
			})
		})
	})
	native.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
		native.Button(a.t("Close")).OnClick(func() { a.show("") })
		a.actionButton(true, "mount", a.t("Mount"), func() {
			m := backend.Mount{Path: strings.TrimSpace(mountPath.Peek()), Kind: kind.Peek(), Name: strings.TrimSpace(name.Peek()), Endpoint: strings.TrimSpace(endpoint.Peek()), Bucket: strings.TrimSpace(bucket.Peek()), AccessKeyID: accessID.Peek(), AccessKeySecret: secret.Peek(), Region: strings.TrimSpace(region.Peek())}
			if m.Path == "" {
				a.showError(a.t("Mount path is required"))
				return
			}
			if m.Kind == "R2" {
				suffix := m.Name
				if suffix == "" {
					suffix = "default"
				}
				m.Bucket = inst.WorkerID + "-" + suffix
			} else if m.Endpoint == "" || m.Bucket == "" {
				a.showError(a.t("Enter endpoint and bucket"))
				return
			}
			instID := a.selectedInstance.Peek()
			a.run("mount", func() error {
				return a.client.Mount(instID, m)
			}, func() {
				a.loadSelected()
				time.AfterFunc(450*time.Millisecond, func() { a.winCtx.Post(func() { a.show("") }) })
			})
		})
	})
}

func (a *App) domainsModal(p palette) {
	a.modalTitle(a.t("Domains & mTLS"), a.t("Custom domains and client certificates."), p)
	setCerts := func(host string, certs []backend.Certificate) {
		next := slices.Clone(a.instances.Peek())
		for i := range next {
			doms := slices.Clone(next[i].Domains)
			for j := range doms {
				if doms[j].Hostname == host {
					doms[j].Certificates = certs
				}
			}
			next[i].Domains = doms
		}
		a.instances.Set(next)
	}
	if inst, ok := a.instance(); ok && len(inst.Domains) > 0 {
		domains := slices.Clone(inst.Domains)
		session := a.session
		go func() {
			for _, d := range domains {
				certs, err := a.client.ListCertificates(d.Hostname)
				if err != nil {
					a.winCtx.Post(func() { a.handleRemoteError(err) })
					return
				}
				host := d.Hostname
				a.winCtx.Post(func() {
					if a.session == session {
						setCerts(host, certs)
					}
				})
			}
		}()
	}
	host := native.NewSignal("")
	native.Text(a.t("ATTACH DOMAIN")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
	native.Row().Style(s.Gap(8)).Children(func() {
		native.TextInput(host).Style(s.Grow(1), s.Height(32))
		a.actionButton(true, "attach", a.t("Attach"), func() {
			instID, hostname := a.selectedInstance.Peek(), host.Peek()
			var list []backend.Instance
			a.run("attach", func() error {
				if err := a.client.AttachDomain(instID, hostname); err != nil {
					return err
				}
				var err error
				list, err = a.client.ListInstances()
				return err
			}, func() {
				a.setInstances(list)
			})
			host.Set("")
		})
	})
	native.Text(a.t("ATTACHED DOMAINS")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
	native.Dynamic(func() {
		tag := a.selectedInstance.Get()
		var inst backend.Instance
		for _, v := range a.instances.Get() {
			if v.Tag == tag {
				inst = v
				break
			}
		}
		if len(inst.Domains) == 0 {
			native.Text(a.t("No custom domains attached")).Style(s.FontSize(12), s.TextColor(p.subtle))
		}
		for _, domain := range inst.Domains {
			dom := domain
			native.Column().Style(s.Padding(10), s.Gap(7), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
				native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					native.Icon(iconGlobe).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
					native.Text(dom.Hostname).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.text))
					a.actionButton(false, "issue:"+dom.Hostname, a.t("Issue .pfx"), func() {
						var certs []backend.Certificate
						a.run("issue:"+dom.Hostname, func() error {
							data, err := a.client.IssueCertificate(dom.Hostname)
							if err != nil {
								return err
							}
							certs, _ = a.client.ListCertificates(dom.Hostname)
							local, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("Save certificate"), DefaultPath: dom.Hostname + ".pfx", Filters: []mygo.FileFilter{{Name: a.t("PFX certificate"), Extensions: []string{"pfx"}}}})
							if err != nil || local == "" {
								return err
							}
							return os.WriteFile(local, data, 0600)
						}, func() {
							setCerts(dom.Hostname, certs)
						})
					}, s.FontSize(11))
					a.actionButton(false, "detach:"+dom.Hostname, a.t("Detach"), func() {
						var list []backend.Instance
						a.run("detach:"+dom.Hostname, func() error {
							if err := a.client.DetachDomain(dom.Hostname); err != nil {
								return err
							}
							var err error
							list, err = a.client.ListInstances()
							return err
						}, func() {
							a.setInstances(list)
						})
					}, s.FontSize(11), s.TextColor(p.danger))
				})
				for _, cert := range dom.Certificates {
					c := cert
					native.Row().Style(s.Padding(3, 0), s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Text(c.ID).Style(s.Grow(1), s.FontSize(11), s.Font("monospace"), s.TextColor(p.muted))
						native.Text(a.t("Expires %s", c.ExpiresOn)).Style(s.FontSize(11), s.TextColor(p.muted))
						a.actionButton(false, "revoke:"+c.ID, a.t("Revoke"), func() {
							var certs []backend.Certificate
							a.run("revoke:"+c.ID, func() error {
								if err := a.client.RevokeCertificate(dom.Hostname, c.ID); err != nil {
									return err
								}
								var err error
								certs, err = a.client.ListCertificates(dom.Hostname)
								return err
							}, func() {
								setCerts(dom.Hostname, certs)
							})
						}, s.FontSize(11), s.TextColor(p.danger))
					})
				}
			})
		}
	})
	native.Button(a.t("Close")).OnClick(func() { a.show("") })
}

func (a *App) accessModal(p palette) {
	inst, _ := a.instance()
	a.modalTitle(a.t("Access Info"), a.t("The URL below can also be used directly as a WebDAV address."), p)
	url := inst.URL
	if url == "" {
		url = "https://" + inst.WorkerID + ".workers.dev"
	}
	copyLine := func(label, value string, divider bool) {
		key := "copy:" + label
		rowStyle := []s.Attr{s.Align(s.Center), s.Gap(8), s.Padding(8, 10)}
		if divider {
			rowStyle = append(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.border))
		}
		native.Row().Style(rowStyle...).Children(func() {
			native.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				native.Text(a.t(label)).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(p.subtle))
				native.Text(value).Style(s.FontSize(12), s.Font("monospace"), s.TextColor(p.text), s.MaxLines(1))
			})
			native.ButtonBase().Label(a.t("Copy")).Tooltip(a.t("Copy")).Style(s.Width(26), s.Height(26), s.Padding(0), s.Radius(6), s.Hover(s.Background(p.hover)), s.Dynamic(func() s.Attr {
				if a.done.Has(key) {
					return s.TextColor(p.success)
				}
				return s.TextColor(p.muted)
			})).OnClick(func() {
				if err := mygo.Clipboard.Write(transfer.TextData(value)); err != nil {
					a.showError(err.Error())
				} else {
					a.flashDone(key)
				}
			}).Children(func() {
				native.Icon(func() *native.SVG {
					if a.done.Has(key) {
						return iconCheck
					}
					return iconCopy
				}).Style(s.Width(14), s.Height(14))
			})
		})
	}
	native.Column().Style(s.Radius(8), s.Background(p.wash), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
		copyLine("WORKER ID", inst.WorkerID, false)
		copyLine("WORKER URL", url, true)
		if len(inst.Domains) > 0 {
			copyLine("CUSTOM DOMAIN", "https://"+inst.Domains[0].Hostname, true)
		}
	})
	user := native.NewSignal(inst.Username)
	password := native.NewSignal("")
	native.Column().Style(s.Gap(8), s.Margin(4, 0, 0, 0), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.border)).Children(func() {
		native.Text(a.t("UPDATE CREDENTIALS")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted))
		native.Row().Style(s.Gap(8)).Children(func() {
			native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("USERNAME", false, user, p, false) })
			native.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { a.field("PASSWORD", false, password, p, true) })
		})
	})
	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(4, 0, 0, 0)).Children(func() {
		native.Button(a.t("Close")).OnClick(func() { a.show("") })
		a.actionButton(true, "creds", a.t("Save"), func() {
			userValue, passwordValue := strings.TrimSpace(user.Peek()), password.Peek()
			if userValue == "" || passwordValue == "" {
				a.showError(a.t("Enter both username and password"))
				return
			}
			var updated backend.Instance
			a.run("creds", func() error {
				var err error
				updated, err = a.client.Deploy(inst.Tag, userValue, passwordValue)
				return err
			}, func() {
				next := slices.Clone(a.instances.Peek())
				for i := range next {
					if next[i].Tag == inst.Tag {
						next[i].URL, next[i].WorkerID, next[i].Version, next[i].Username = updated.URL, updated.WorkerID, updated.Version, userValue
						break
					}
				}
				a.instances.Set(next)
				password.Set("")
			})
		})
	})
}

func (a *App) sharesModal(p palette) {
	inst, _ := a.instance()
	a.modalTitle(a.t("Active Shares"), a.t("Read-only share links expire automatically."), p)
	shares := native.NewAsync(func() string { return inst.Tag }, func(_ context.Context, tag string) ([]backend.Share, error) {
		return a.client.ListShares(tag)
	})
	native.Errored(func(err error, _ func()) {
		native.Text(err.Error()).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
	}, func() {
		native.Loading(func() {
			native.Text(a.t("Loading...")).Style(s.FontSize(11), s.TextColor(p.subtle))
		}, func() {
			native.Dynamic(func() {
				list := shares.Get()
				if len(list) == 0 {
					native.Text(a.t("No active shares")).Style(s.FontSize(11), s.TextColor(p.subtle))
					return
				}
				native.Column().Style(s.Gap(6)).Children(func() {
					for _, item := range list {
						native.Column().Style(s.Padding(8), s.Radius(6), s.Background(p.wash), s.Gap(2)).Children(func() {
							native.Text(strings.Join(item.Paths, ", ")).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(p.text), s.MaxLines(2))
							native.Text(a.t("Expires %s", item.Exp.Local().Format("2006-01-02 15:04"))).Style(s.FontSize(10), s.TextColor(p.muted))
						})
					}
				})
			})
		})
	})
	native.Row().Style(s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Close")).OnClick(func() { a.show("") })
	})
}

func (a *App) destroyModal(p palette) {
	inst, _ := a.instance()
	confirm := native.NewSignal("")
	a.modalTitle(a.t("Destroy Instance"), a.t("This permanently removes the instance and its files."), p)
	native.Text(a.t("Destroy “%s”?", inst.Tag)).Style(s.FontSize(13), s.TextColor(p.danger))
	native.TextInput(confirm).Placeholder(inst.Tag).Style(s.Height(32), s.Width(s.Fill), s.FontSize(12), s.BorderColor(p.border), s.Background(p.base))
	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Cancel")).OnClick(func() { a.show("") })
		native.PrimaryButton("").Disabled(func() bool { return confirm.Get() != inst.Tag || a.busy.Has("destroy") }).Style(s.Gap(6), s.Background(liveColors.danger)).OnClick(func() {
			a.run("destroy", func() error {
				return a.client.Destroy(inst.Tag)
			}, func() {
				next := slices.DeleteFunc(slices.Clone(a.instances.Peek()), func(v backend.Instance) bool { return v.Tag == inst.Tag })
				a.instances.Set(next)
				if a.selectedInstance.Peek() == inst.Tag {
					if len(next) > 0 {
						a.selectedInstance.Set(next[0].Tag)
					} else {
						a.selectedInstance.Set("")
					}
					a.path.Set("/")
					a.entries.Set(nil)
					a.selectedFiles.Clear()
				}
				a.loadSelected()
				time.AfterFunc(450*time.Millisecond, func() { a.winCtx.Post(func() { a.show("") }) })
			})
		}).Children(func() {
			native.Show(func() bool { return a.busy.Has("destroy") }, func() {
				native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
			})
			native.Text(a.t("Destroy"))
		})
	})
}

func (a *App) shareModal(p palette) {
	targets := a.modalTargets
	if len(targets) == 0 {
		a.showError(a.t("No files selected"))
		return
	}
	subtitle := targets[0].Path
	if len(targets) > 1 {
		subtitle = a.t("%d items", len(targets))
	}
	a.modalTitle(a.t("Share"), subtitle, p)
	native.Text(a.t("Read-only link. Cannot be revoked before expiration; deleting a file removes it from the share.")).Style(s.FontSize(11), s.TextColor(p.subtle))
	expires := native.NewSignal("1h")
	customVal := native.NewSignal("2")
	customUnit := native.NewSignal("h")
	link := native.NewSignal("")
	expiresAt := native.NewSignal("")
	native.Text(a.t("EXPIRES")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted))
	native.DynamicOn(expires.Get, func(current string) {
		native.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
			for _, label := range []string{"15m", "1h", "1d", "7d", "Custom"} {
				choice := label
				button := native.Button(a.t(choice)).OnClick(func() { expires.Set(choice) })
				if current == choice {
					button.Style(s.Background(p.chosen), s.BorderColor(p.strong), s.FontWeight(s.Bold))
				}
			}
		})
	})
	native.Show(func() bool { return expires.Get() == "Custom" }, func() {
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.TextInput(customVal).Style(s.Width(72), s.Height(30), s.FontSize(12), s.BorderColor(p.border), s.Background(p.base))
			native.DynamicOn(customUnit.Get, func(current string) {
				native.Row().Style(s.Gap(4)).Children(func() {
					for _, u := range []string{"m", "h", "d"} {
						unit := u
						btn := native.Button(unit).OnClick(func() { customUnit.Set(unit) })
						if current == unit {
							btn.Style(s.Background(p.chosen), s.BorderColor(p.strong), s.FontWeight(s.Bold))
						}
					}
				})
			})
		})
	})
	native.Show(func() bool { return link.Get() != "" }, func() {
		native.Text(a.t("SHARE LINK")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
		native.Row().Style(s.Align(s.Center), s.Gap(6), s.Padding(8), s.Radius(6), s.Background(p.wash)).Children(func() {
			native.Text(link.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.Font("monospace"), s.TextColor(p.text), s.MaxLines(2))
			native.Show(func() bool { return a.done.Has("copy:share") }, func() {
				icon(iconCheck, a.t("Copied"), func() {}).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Success), s.Background(s.Palette.Success.Alpha(0.15)), s.Hover(s.Background(s.Palette.Success.Alpha(0.15))))
			}, func() {
				icon(iconCopy, a.t("Copy link"), func() {
					if err := mygo.Clipboard.Write(transfer.TextData(link.Peek())); err != nil {
						a.showError(err.Error())
					} else {
						a.flashDone("copy:share")
					}
				}).Style(s.Width(24), s.Height(24))
			})
		})
		native.Text(expiresAt.Get).Style(s.FontSize(10), s.TextColor(p.muted))
	})
	ttls := map[string]int{"15m": 15 * 60, "1h": 60 * 60, "1d": 24 * 60 * 60, "7d": 7 * 24 * 60 * 60}
	resolveTTL := func() (int, error) {
		if choice := expires.Peek(); choice != "Custom" {
			return ttls[choice], nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(customVal.Peek()))
		if err != nil || n <= 0 {
			return 0, errors.New(a.t("Enter a positive duration"))
		}
		mult := map[string]int{"m": 60, "h": 3600, "d": 86400}[customUnit.Peek()]
		ttl := n * mult
		if ttl > 30*86400 {
			return 0, errors.New(a.t("Maximum expiration is 30 days"))
		}
		return ttl, nil
	}
	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Close")).OnClick(func() { a.show("") })
		a.actionButton(true, "share", a.t("Create link"), func() {
			inst, _ := a.instance()
			var url, exp string
			a.run("share", func() error {
				ttl, err := resolveTTL()
				if err != nil {
					return err
				}
				url, err = a.client.CreateShare(inst, targets, ttl)
				if err != nil {
					return err
				}
				exp = a.t("Expires %s", time.Now().Add(time.Duration(ttl)*time.Second).Format("2006-01-02 15:04"))
				return nil
			}, func() {
				link.Set(url)
				expiresAt.Set(exp)
				if err := mygo.Clipboard.Write(transfer.TextData(url)); err == nil {
					a.flashDone("copy:share")
				}
			})
		})
	})
}
