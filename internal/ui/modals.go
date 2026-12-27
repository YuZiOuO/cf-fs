package ui

import (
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
		case "copy", "copyone", "move", "moveone":
			a.transferModal(p, kind == "copy" || kind == "copyone", kind == "copyone" || kind == "moveone")
		case "share", "shareone":
			a.shareModal(p, kind == "shareone")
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

func (a *App) buttons(key, confirm string, fn func(), danger bool) {
	native.Row().Style(s.Justify(s.End), s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Cancel")).OnClick(a.close)
		var extra []s.Attr
		if danger {
			extra = append(extra, s.Background(colors(a.snap().Theme).danger))
		}
		a.actionButton(true, key, confirm, fn, extra...)
	})
}

func (a *App) transferModal(p palette, copyOp, one bool) {
	d := a.snap()
	instID := d.SelectedInstance
	ids := d.SelectedFiles
	if one {
		ids = []string{a.target}
	}
	title, action, key := a.t("Move Items"), a.t("Move"), "move"
	if copyOp {
		title, action, key = a.t("Copy Items"), a.t("Copy"), "copy"
	}
	a.modalTitle(title, a.t("Select a destination folder for %d item(s).", len(ids)), p)

	dest := native.NewSignal("/")
	expanded := native.NewSet("/")
	treeRev := native.NewSignal(0)
	loaded := map[string]bool{}
	loading := map[string]bool{}
	loadDir := func(dir string) {
		if instID == "" || loaded[dir] || loading[dir] {
			return
		}
		loading[dir] = true
		go func() {
			_, _ = a.client.ListDir(instID, dir)
			mygo.RunOnMain(func() {
				delete(loading, dir)
				loaded[dir] = true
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
		a.rev.Get()
		var dirs []string
		for _, f := range a.snap().Files {
			if f.Dir && f.InstanceID == instID && path.Dir(f.Path) == dir && f.Path != "/" {
				dirs = append(dirs, f.Path)
			}
		}
		slices.Sort(dirs)
		if len(dirs) == 0 && loaded[dir] {
			return nil
		}
		if dirs == nil {
			return []string{}
		}
		return dirs
	}, func(dir string, _ native.TreeRow) {
		label := path.Base(dir)
		if dir == "/" {
			if inst, ok := a.snap().Instance(); ok {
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

	a.buttons(key, action, func() {
		target := dest.Peek()
		if target == "" {
			target = "/"
		}
		a.run(key, func() error {
			var err error
			if copyOp {
				err = a.client.Copy(a.snap().SelectedInstance, ids, target)
			} else {
				err = a.client.Move(a.snap().SelectedInstance, ids, target)
			}
			if err != nil {
				return err
			}
			mygo.RunOnMain(func() { a.update(func(d *uiData) { d.SelectedFiles = nil }) })
			return nil
		}, true)
	}, false)
}

func (a *App) accountsModal(p palette) {
	a.modalTitle(a.t("Select Account"), a.t("Choose a Cloudflare account to use."), p)
	for _, account := range a.accounts {
		acc := account
		native.Button("").Label(acc.Name).Disabled(func() bool { a.rev.Get(); return a.busy["select:"+acc.ID] }).Style(s.Width(s.Fill), s.Padding(10), s.Justify(s.Start), s.Background(p.base), s.BorderColor(p.border)).OnClick(func() {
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
	d := a.snap()
	inst, _ := d.Instance()
	tag := native.NewSignal("")
	user := native.NewSignal("")
	password := native.NewSignal("")
	title := a.t("Deploy New Instance")
	action := a.t("Deploy")
	subtitle := ""
	if update {
		title = a.t("Update Instance")
		action = a.t("Update")
		tag.Set(inst.Tag)
		user.Set(inst.Username)
		if target := a.client.Version; inst.Version == target {
			subtitle = a.t("Version %s (up to date)", inst.Version)
		} else {
			subtitle = a.t("Version %s -> %s", inst.Version, target)
		}
	}
	a.modalTitle(title, subtitle, p)
	if update {
		native.Column().Style(s.Gap(5)).Children(func() {
			native.Text(a.t("TAG")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted))
			native.TextInput(tag).ReadOnly(true).Style(s.Height(32), s.Width(s.Fill), s.FontSize(12), s.Background(p.wash))
		})
	} else {
		a.field("TAG", false, tag, p, false)
	}
	a.field("USERNAME", true, user, p, false)
	a.field("PASSWORD", true, password, p, true)
	key := "deploy"
	if update {
		key = "update"
	}
	a.buttons(key, action, func() {
		tagValue, userValue, passwordValue := strings.TrimSpace(tag.Peek()), strings.TrimSpace(user.Peek()), password.Peek()
		if (userValue == "") != (passwordValue == "") {
			a.showError(a.t("Enter both username and password"))
			return
		}
		if update {
			a.run("update", func() error { _, err := a.client.Deploy(inst.ID, userValue, passwordValue); return err }, true)
		} else {
			if tagValue == "" {
				a.showError(a.t("Tag is required"))
				return
			}
			a.run("deploy", func() error {
				inst, err := a.client.Deploy(tagValue, userValue, passwordValue)
				if err != nil {
					return err
				}
				mygo.RunOnMain(func() { a.update(func(d *uiData) { d.SelectedInstance, d.Path, d.SelectedFiles = inst.ID, "/", nil }) })
				return nil
			}, true)
		}
	}, false)
}

func (a *App) mountsModal(p palette) {
	inst, _ := a.snap().Instance()
	a.modalTitle(a.t("Mounts"), a.t("Connect R2 or S3 storage to this instance."), p)
	native.Text(a.t("CONNECTED STORAGE")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
	native.DynamicOn(a.rev.Get, func(_ int) {
		inst, _ := a.snap().Instance()
		if len(inst.Mounts) == 0 {
			native.Text(a.t("No mounts yet")).Style(s.FontSize(12), s.TextColor(p.subtle))
		}
		for _, m := range inst.Mounts {
			native.Row().Style(s.Padding(8, 10), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border), s.Align(s.Center), s.Gap(8)).Children(func() {
				native.Text(m.Path).Style(s.Grow(1), s.FontSize(12), s.Font("monospace"), s.TextColor(p.text))
				native.Text(m.Kind).Style(s.FontSize(10), s.TextColor(p.muted))
				native.Text(m.Bucket).Style(s.FontSize(11), s.TextColor(p.muted))
				a.actionButton(false, "unmount:"+m.ID, a.t("Unmount"), func() {
					a.run("unmount:"+m.ID, func() error { return a.client.Unmount(a.snap().SelectedInstance, m.ID) }, false)
				}, s.FontSize(11), s.TextColor(p.danger))
			})
		}
	})
	kind := native.NewSignal("R2")
	mountPath := native.NewSignal("")
	name := native.NewSignal("")
	endpoint := native.NewSignal("")
	bucket := native.NewSignal("")
	accessID := native.NewSignal("")
	secret := native.NewSignal("")
	region := native.NewSignal("")
	native.Text(a.t("ADD MOUNT")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
	native.Row().Style(s.Gap(6)).Children(func() {
		native.DynamicOn(kind.Get, func(current string) {
			for _, label := range []string{"R2", "S3"} {
				background, border, text, weight := s.RGBA(0, 0, 0, 0), s.RGBA(0, 0, 0, 0), liveColors.muted, s.Medium
				hover := s.Palette.SurfaceHover
				if current == label {
					background, border, text, weight = liveColors.chosen, liveColors.strong, liveColors.text, s.Bold
					hover = liveColors.chosen
				}
				native.Button(label).Style(s.Height(28), s.Padding(3, 12), s.Radius(6), s.BorderWidth(1), s.BorderColor(border), s.Background(background), s.TextColor(text), s.FontWeight(weight), s.Hover(s.Background(hover))).OnClick(func() { kind.Set(label) })
			}
		})
	})
	a.field("MOUNT PATH", false, mountPath, p, false)
	native.Show(func() bool { return kind.Get() == "R2" }, func() {
		a.field("BUCKET NAME", true, name, p, false)
	}, func() {
		a.field("ENDPOINT", false, endpoint, p, false).OnFocusLeave(func() {
			if v := strings.TrimSpace(endpoint.Peek()); v != "" && !strings.Contains(v, "://") {
				endpoint.Set("https://" + v)
			}
		})
		a.field("BUCKET", false, bucket, p, false)
		a.field("ACCESS KEY ID", false, accessID, p, false)
		a.field("ACCESS KEY SECRET", false, secret, p, true)
		a.field("REGION", true, region, p, false)
	})
	native.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
		native.Button(a.t("Close")).OnClick(a.close)
		native.PrimaryButton("").Disabled(func() bool { a.rev.Get(); return a.busy["mount"] }).Style(s.Gap(6), s.Dynamic(func() s.Attr {
			a.rev.Get()
			if a.done["mount"] {
				return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
			}
			return s.Of()
		}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).OnClick(func() {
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
			a.run("mount", func() error { return a.client.AddMount(a.snap().SelectedInstance, m) }, true)
		}).Children(func() {
			native.Show(func() bool { a.rev.Get(); return a.busy["mount"] }, func() {
				native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
			})
			native.Show(func() bool { a.rev.Get(); return a.done["mount"] && !a.busy["mount"] }, func() {
				native.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.AccentText))
			}, func() {
				native.Text(func() string { return a.t("Mount %s", kind.Get()) })
			})
		})
	})
}

func (a *App) domainsModal(p palette) {
	a.modalTitle(a.t("Domains & mTLS"), a.t("Custom domains and client certificates."), p)
	host := native.NewSignal("")
	native.Text(a.t("ATTACH DOMAIN")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
	native.Row().Style(s.Gap(8)).Children(func() {
		native.TextInput(host).Style(s.Grow(1), s.Height(32))
		a.actionButton(true, "attach", a.t("Attach"), func() {
			hostname := host.Peek()
			a.run("attach", func() error { return a.client.AttachDomain(a.snap().SelectedInstance, hostname) }, false)
			host.Set("")
		})
	})
	native.Text(a.t("ATTACHED DOMAINS")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
	native.DynamicOn(a.rev.Get, func(_ int) {
		inst, _ := a.snap().Instance()
		if len(inst.Domains) == 0 {
			native.Text(a.t("No custom domains attached")).Style(s.FontSize(12), s.TextColor(p.subtle))
		}
		for _, domain := range inst.Domains {
			native.Column().Style(s.Padding(10), s.Gap(7), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
				native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					native.Icon(iconGlobe).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
					native.Text(domain.Hostname).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.text))
					a.actionButton(false, "issue:"+domain.Hostname, a.t("Issue .pfx"), func() {
						a.run("issue:"+domain.Hostname, func() error {
							data, err := a.client.IssueCertificate(domain.Hostname)
							if err != nil {
								return err
							}
							local, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("Save certificate"), DefaultPath: domain.Hostname + ".pfx", Filters: []mygo.FileFilter{{Name: a.t("PFX certificate"), Extensions: []string{"pfx"}}}})
							if err != nil || local == "" {
								return err
							}
							if err := os.WriteFile(local, data, 0600); err != nil {
								return err
							}
							return nil
						}, false)
					}, s.FontSize(11))
					a.actionButton(false, "detach:"+domain.Hostname, a.t("Detach"), func() {
						a.run("detach:"+domain.Hostname, func() error { return a.client.DetachDomain(domain.Hostname) }, false)
					}, s.FontSize(11), s.TextColor(p.danger))
				})
				for _, cert := range domain.Certificates {
					native.Row().Style(s.Padding(3, 0), s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Text(cert.ID).Style(s.Grow(1), s.FontSize(11), s.Font("monospace"), s.TextColor(p.muted))
						native.Text(a.t("Expires %s", cert.ExpiresOn)).Style(s.FontSize(11), s.TextColor(p.muted))
						a.actionButton(false, "revoke:"+cert.ID, a.t("Revoke"), func() {
							a.run("revoke:"+cert.ID, func() error { return a.client.RevokeCertificate(cert.ID) }, false)
						}, s.FontSize(11), s.TextColor(p.danger))
					})
				}
			})
		}
	})
	native.Button(a.t("Close")).OnClick(a.close)
}

func (a *App) accessModal(p palette) {
	d := a.snap()
	inst, _ := d.Instance()
	a.modalTitle(a.t("Access Info"), a.t("The URL below can also be used directly as a WebDAV address."), p)
	url := inst.URL
	if url == "" {
		url = "https://" + inst.WorkerID + ".workers.dev"
	}
	copyLine := func(label, value string) {
		key := "copy:" + label
		native.Text(a.t(label)).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(p.muted), s.Margin(8, 0, 0, 0))
		native.Row().Style(s.Align(s.Center), s.Gap(6), s.Padding(8), s.Radius(6), s.Background(p.wash)).Children(func() {
			native.Text(value).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.Font("monospace"), s.TextColor(p.text), s.MaxLines(1))
			a.actionButton(false, key, a.t("Copy"), func() {
				if err := mygo.Clipboard.Write(transfer.TextData(value)); err != nil {
					a.showError(err.Error())
				} else {
					a.flashDone(key)
				}
			}, s.FontSize(11))
		})
	}
	copyLine("WORKER ID", inst.WorkerID)
	copyLine("WORKER URL", url)
	if len(inst.Domains) > 0 {
		copyLine("CUSTOM DOMAIN", "https://"+inst.Domains[0].Hostname)
	}
	if inst.Username != "" {
		copyLine("USERNAME", inst.Username)
	}
	native.Button(a.t("Close")).OnClick(a.close)
}

func (a *App) sharesModal(p palette) {
	inst, _ := a.snap().Instance()
	a.modalTitle(a.t("Active Shares"), a.t("Read-only share links expire automatically."), p)
	var shares []backend.Share
	sharesState := native.NewSignal(0)
	go func() {
		list, err := a.client.ListShares(inst.ID)
		mygo.RunOnMain(func() {
			if err != nil {
				a.modalErr.Set(err.Error())
			} else {
				shares = list
			}
			sharesState.Set(len(shares) + 1)
		})
	}()
	native.DynamicOn(sharesState.Get, func(state int) {
		if state == 0 {
			native.Text(a.t("Loading...")).Style(s.FontSize(11), s.TextColor(p.subtle))
			return
		}
		if len(shares) == 0 {
			native.Text(a.t("No active shares")).Style(s.FontSize(11), s.TextColor(p.subtle))
			return
		}
		native.Column().Style(s.Gap(6)).Children(func() {
			for _, item := range shares {
				native.Column().Style(s.Padding(8), s.Radius(6), s.Background(p.wash), s.Gap(2)).Children(func() {
					native.Text(strings.Join(item.Paths, ", ")).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(p.text), s.MaxLines(2))
					native.Text(a.t("Expires %s", item.Exp.Local().Format("2006-01-02 15:04"))).Style(s.FontSize(10), s.TextColor(p.muted))
				})
			}
		})
	})
	native.Row().Style(s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
		native.Button(a.t("Close")).OnClick(a.close)
	})
}

func (a *App) destroyModal(p palette) {
	inst, _ := a.snap().Instance()
	a.modalTitle(a.t("Destroy Instance"), a.t("This permanently removes the instance and its files."), p)
	native.Text(a.t("Destroy “%s”?", inst.Tag)).Style(s.FontSize(13), s.TextColor(p.danger))
	a.buttons("destroy", a.t("Destroy"), func() {
		a.run("destroy", func() error {
			if err := a.client.Destroy(inst.ID); err != nil {
				return err
			}
			instances := a.client.Instances()
			mygo.RunOnMain(func() {
				a.update(func(d *uiData) {
					if d.SelectedInstance == inst.ID {
						d.SelectedInstance = ""
						if len(instances) > 0 {
							d.SelectedInstance = instances[0].ID
						}
						d.Path, d.SelectedFiles = "/", nil
					}
				})
			})
			return nil
		}, true)
	}, true)
}

func (a *App) shareModal(p palette, single bool) {
	d := a.snap()
	var targets []backend.File
	if single {
		if i := slices.IndexFunc(d.Files, func(f backend.File) bool { return f.ID == a.target }); i >= 0 {
			targets = append(targets, d.Files[i])
		}
	} else {
		for _, id := range d.SelectedFiles {
			if i := slices.IndexFunc(d.Files, func(f backend.File) bool { return f.ID == id }); i >= 0 {
				targets = append(targets, d.Files[i])
			}
		}
	}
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
			native.DynamicOn(a.rev.Get, func(_ int) {
				if a.done["copy:share"] {
					icon(iconCheck, a.t("Copied"), func() {}).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.Success), s.Background(s.Palette.Success.Alpha(0.15)), s.Hover(s.Background(s.Palette.Success.Alpha(0.15))))
					return
				}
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
		native.Button(a.t("Close")).OnClick(a.close)
		a.actionButton(true, "share", a.t("Create link"), func() {
			a.run("share", func() error {
				ttl, err := resolveTTL()
				if err != nil {
					return err
				}
				inst, _ := a.snap().Instance()
				url, err := a.client.Share(inst, targets, ttl)
				if err != nil {
					return err
				}
				exp := a.t("Expires %s", time.Now().Add(time.Duration(ttl)*time.Second).Format("2006-01-02 15:04"))
				mygo.RunOnMain(func() {
					link.Set(url)
					expiresAt.Set(exp)
				})
				if err := mygo.Clipboard.Write(transfer.TextData(url)); err == nil {
					mygo.RunOnMain(func() { a.flashDone("copy:share") })
				}
				return nil
			}, false)
		})
	})
}
