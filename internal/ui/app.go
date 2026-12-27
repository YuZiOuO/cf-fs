package ui

import (
	"cmp"
	"errors"
	"math"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

type App struct {
	client          *backend.Client
	mu              sync.RWMutex
	ui              uiData
	rev             *native.Signal[int]
	transferRev     *native.Signal[int]
	lang            *native.Signal[lang]
	modal           *native.Signal[string]
	folderOpen      *native.Signal[bool]
	concurrencyOpen *native.Signal[bool]
	concurrency     *native.Signal[float64]
	pop             *native.Signal[bool]
	refreshing      *native.Signal[bool]
	modalErr        *native.Signal[string]
	winCtx          *native.Context
	loading         int
	busy            map[string]bool
	done            map[string]bool
	session         int64
	target          string
	accounts        []backend.Account
}

type sortMode string

const (
	sortByName     sortMode = "name"
	sortBySize     sortMode = "size"
	sortByModified sortMode = "modified"
)

type uiData struct {
	Instances                          []backend.Instance
	Files                              []backend.File
	Transfers                          []backend.Transfer
	SelectedInstance, Path             string
	SelectedFiles                      []string
	Sort                               sortMode
	Theme                              themeMode
	Lang                               lang
	SidebarCollapsed                   bool
	Connection, AccountID, AccountName string
}

func (d uiData) Instance() (backend.Instance, bool) {
	for _, v := range d.Instances {
		if v.ID == d.SelectedInstance {
			return v, true
		}
	}
	return backend.Instance{}, false
}
func (d uiData) CurrentFiles() []backend.File {
	out := make([]backend.File, 0)
	for _, f := range d.Files {
		if f.InstanceID != d.SelectedInstance || path.Dir(f.Path) != d.Path || strings.HasPrefix(path.Base(f.Path), ".") {
			continue
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b backend.File) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		switch d.Sort {
		case sortBySize:
			if a.Size != b.Size {
				return cmp.Compare(a.Size, b.Size)
			}
		case sortByModified:
			if !a.Modified.Equal(b.Modified) {
				return b.Modified.Compare(a.Modified)
			}
		}
		return cmp.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
	})
	return out
}

func New(c *backend.Client) *App {
	a := &App{client: c, busy: map[string]bool{}, done: map[string]bool{}, ui: uiData{Path: "/", Sort: sortByName, Theme: lightTheme, Lang: detectLang(), Connection: "Connecting"}}
	if instances := c.Instances(); len(instances) > 0 {
		a.ui.SelectedInstance = instances[0].ID
	}
	if connected, account := c.Session(); connected {
		a.ui.Connection, a.ui.AccountID, a.ui.AccountName = "Connected", account.ID, account.Name
	}
	return a
}

func (a *App) update(fn func(*uiData)) {
	a.mu.Lock()
	fn(&a.ui)
	a.mu.Unlock()
}
func (a *App) snap() uiData {
	a.mu.RLock()
	d := a.ui
	d.SelectedFiles = slices.Clone(d.SelectedFiles)
	a.mu.RUnlock()
	d.Instances, d.Files, d.Transfers = a.client.Instances(), a.client.Files(), a.client.Transfers()
	return d
}
func (a *App) selectInstance(id string) {
	for _, v := range a.client.Instances() {
		if v.ID == id {
			a.update(func(d *uiData) { d.SelectedInstance, d.Path, d.SelectedFiles = id, "/", nil })
			return
		}
	}
}
func (a *App) selectFile(id string, additive bool) {
	a.update(func(d *uiData) {
		if !additive {
			d.SelectedFiles = []string{id}
			return
		}
		if i := slices.Index(d.SelectedFiles, id); i >= 0 {
			d.SelectedFiles = slices.Delete(d.SelectedFiles, i, i+1)
		} else {
			d.SelectedFiles = append(d.SelectedFiles, id)
		}
	})
}

func (a *App) flashDone(key string) {
	a.done[key] = true
	a.refresh()
	time.AfterFunc(1200*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			delete(a.done, key)
			a.refresh()
		})
	})
}

func (a *App) actionButton(primary bool, key, label string, fn func(), extra ...s.Attr) native.Element {
	var btn native.Element
	spinColor := s.Palette.TextMuted
	checkColor := s.Palette.Success
	if primary {
		btn = native.PrimaryButton("")
		spinColor = s.Palette.AccentText
		checkColor = s.Palette.AccentText
	} else {
		btn = native.Button("")
	}
	attrs := append([]s.Attr{s.Gap(6), s.Dynamic(func() s.Attr {
		a.rev.Get()
		if !a.done[key] {
			return s.Of()
		}
		if primary {
			return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
		}
		return s.Of(s.Background(s.Palette.Success.Alpha(0.15)), s.Hover(s.Background(s.Palette.Success.Alpha(0.15))), s.TextColor(s.Palette.Success), s.BorderColor(s.Palette.Success))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 150 * time.Millisecond, Ease: native.EaseOut}})}, extra...)
	return btn.Label(label).Disabled(func() bool { a.rev.Get(); return a.busy[key] }).Style(attrs...).OnClick(fn).Children(func() {
		native.Show(func() bool { a.rev.Get(); return a.busy[key] }, func() {
			native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(spinColor))
		})
		native.Show(func() bool { a.rev.Get(); return a.done[key] && !a.busy[key] }, func() {
			native.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(checkColor))
		}, func() {
			native.Text(label)
		})
	})
}

func (a *App) run(key string, fn func() error, closeModal bool) {
	if a.busy[key] {
		return
	}
	if a.modalErr != nil {
		a.modalErr.Set("")
	}
	a.busy[key] = true
	a.refresh()
	go func() {
		err := fn()
		mygo.RunOnMain(func() {
			delete(a.busy, key)
			if err != nil {
				a.handleRemoteError(err)
				return
			}
			a.flashDone(key)
			if closeModal {
				time.AfterFunc(450*time.Millisecond, func() {
					mygo.RunOnMain(a.close)
				})
			}
			if key == "deploy" || key == "destroy" || key == "mount" || strings.HasPrefix(key, "unmount:") {
				a.loadSelected()
			}
		})
	}()
}

func (a *App) bootstrap() {
	if connected, _ := a.client.Session(); connected {
		return
	}
	session := a.session
	go func() {
		authenticated, id, err := a.client.AuthStatus()
		if err == nil && authenticated && id != "" {
			_, err = a.client.InstancesList()
		}
		if errors.Is(err, backend.ErrUnauthorized) {
			authenticated, id = false, ""
		}
		mygo.RunOnMain(func() {
			if a.session != session {
				return
			}
			connection := "Sign in"
			if authenticated {
				connection = "Connected"
			}
			a.update(func(d *uiData) {
				_, account := a.client.Session()
				d.Connection, d.AccountID, d.AccountName = connection, id, account.Name
				if d.SelectedInstance == "" {
					if instances := a.client.Instances(); len(instances) > 0 {
						d.SelectedInstance = instances[0].ID
					}
				}
			})
			if err != nil {
				a.handleRemoteError(err)
			} else {
				a.refresh()
			}
			if authenticated {
				if id == "" {
					a.loadAccounts(true)
				} else {
					a.loadSelected()
				}
			}
		})
	}()
}

func (a *App) loadSelected() {
	d := a.snap()
	session := a.session
	if d.SelectedInstance == "" {
		return
	}
	a.loading++
	if a.refreshing != nil {
		a.refreshing.Set(true)
	}
	go func() {
		_, mountsErr := a.client.LoadMounts(d.SelectedInstance)
		var filesErr error
		if !errors.Is(mountsErr, backend.ErrUnauthorized) {
			_, filesErr = a.client.ListDir(d.SelectedInstance, d.Path)
		}
		mygo.RunOnMain(func() {
			a.loading--
			if a.loading <= 0 {
				a.loading = 0
				if a.refreshing != nil {
					a.refreshing.Set(false)
				}
			}
			if a.session != session {
				return
			}
			current := a.snap()
			if current.SelectedInstance != d.SelectedInstance || current.Path != d.Path {
				return
			}
			if mountsErr != nil {
				a.handleRemoteError(mountsErr)
				if errors.Is(mountsErr, backend.ErrUnauthorized) {
					return
				}
			}
			if filesErr != nil {
				a.handleRemoteError(filesErr)
			} else {
				a.refresh()
			}
		})
	}()
}

func (a *App) refresh() {
	a.rev.Update(func(n int) int { return n + 1 })
	a.transferRev.Update(func(n int) int { return n + 1 })
}
func (a *App) show(kind string) {
	if a.modalErr != nil {
		a.modalErr.Set("")
	}
	a.modal.Set(kind)
	if kind == "domains" {
		inst, ok := a.snap().Instance()
		if ok {
			go func() {
				for _, d := range inst.Domains {
					if _, err := a.client.LoadCertificates(d.Hostname); err != nil {
						mygo.RunOnMain(func() { a.handleRemoteError(err) })
						return
					}
				}
				mygo.RunOnMain(a.refresh)
			}()
		}
	}
}
func (a *App) showError(msg string) {
	if msg == "" {
		return
	}
	if a.modal != nil && a.modal.Peek() != "" && a.modalErr != nil {
		a.modalErr.Set(msg)
		return
	}
	if a.winCtx != nil {
		a.winCtx.AddToast(native.Toast{Title: msg, Type: "error"})
	}
}

func (a *App) close() {
	if a.modalErr != nil {
		a.modalErr.Set("")
	}
	a.modal.Set("")
}

func (a *App) View() {
	a.winCtx = native.Current()
	a.rev = native.NewSignal(0)
	a.transferRev = native.NewSignal(0)
	a.lang = native.NewSignal(a.snap().Lang)
	a.modal = native.NewSignal("")
	a.modalErr = native.NewSignal("")
	a.folderOpen = native.NewSignal(false)
	a.concurrencyOpen = native.NewSignal(false)
	a.concurrency = native.NewSignal(float64(a.client.MaxTransfers()))
	a.pop = native.NewSignal(false)
	a.refreshing = native.NewSignal(false)
	native.Watch(a.concurrency.Get, func(v, _ float64) { a.client.SetMaxTransfers(int(math.Round(v))) })
	native.Current().SetThemes(theme(lightTheme), theme(darkTheme))
	native.Current().SetTheme(theme(lightTheme))
	a.bootstrap()
	native.DynamicOn(a.lang.Get, func(_ lang) {
		native.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
			a.titlebar()
			native.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() { a.sidebar(); a.files() })
			a.transfers()
		})
		a.modals()
	})
}
func (a *App) titlebar() {
	bar := native.Current().TitleBar()
	native.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(float32(38), b.Height)), s.Padding(0, max(float32(12), b.Right+8), 0, max(float32(12), b.Left+8)))
	}), s.Align(s.Center), s.Gap(8), s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		icon(iconPanel, a.t("Toggle sidebar"), func() {
			a.update(func(d *uiData) { d.SidebarCollapsed = !d.SidebarCollapsed })
			a.refresh()
		}).Style(s.Width(26), s.Height(26))
		a.breadcrumb()
		langLabel := "中"
		if a.snap().Lang == langZH {
			langLabel = "EN"
		}
		native.Button(langLabel).Tooltip(a.t("Switch language")).Style(s.Height(24), s.Padding(0, 7), s.Radius(6), s.FontSize(11), s.FontWeight(s.Medium), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).OnClick(a.toggleLang)
		native.DynamicOn(a.rev.Get, func(_ int) {
			d := a.snap()
			switch d.Connection {
			case "Connected":
				accountOpen := native.NewSignal(false)
				cloudBtn := icon(iconCloud, a.t("Cloudflare account"), func() { accountOpen.Set(!accountOpen.Peek()) }).Style(s.TextColor(s.Palette.Success))
				native.Popover(cloudBtn, accountOpen, func(panel native.Element) {
					panel.Style(s.Width(220), s.Padding(12), s.Gap(8), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(-4))
					native.Column().Style(s.Gap(2)).Children(func() {
						title := d.AccountName
						if title == "" {
							title = "Cloudflare"
						}
						native.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
						native.Text(d.AccountID).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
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
func (a *App) breadcrumb() {
	native.DynamicOn(a.rev.Get, func(_ int) {
		d := a.snap()
		p := colors(d.Theme)
		native.Row().Style(s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			inst, ok := d.Instance()
			if !ok {
				return
			}
			crumb := []s.Attr{s.FontSize(12), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.Padding(2, 6), s.Radius(5), s.Hover(s.Background(s.Palette.SurfaceHover))}
			native.Button(inst.Tag).Style(append(crumb, s.TextColor(p.text))...).OnClick(func() { a.navigate("/") })
			part := ""
			for _, segment := range strings.FieldsFunc(d.Path, func(r rune) bool { return r == '/' }) {
				part += "/" + segment
				dest := part
				native.Text("/").Style(s.TextColor(p.subtle))
				native.Button(segment).Style(append(crumb, s.TextColor(p.muted))...).OnClick(func() { a.navigate(dest) })
			}
		})
	})
}
func (a *App) navigate(p string) {
	p = backend.CleanPath(p)
	if !a.client.HasDir(a.snap().SelectedInstance, p) {
		a.showError(a.t("folder not found"))
		return
	}
	a.update(func(d *uiData) { d.Path, d.SelectedFiles = p, nil })
	a.refresh()
	a.loadSelected()
}

func (a *App) signIn() {
	a.update(func(d *uiData) { d.Connection = "Connecting" })
	a.refresh()
	session := a.session
	go func() {
		complete := func(id string, err error) {
			mygo.RunOnMain(func() {
				if a.session != session {
					return
				}
				if errors.Is(err, backend.ErrUnauthorized) {
					a.handleRemoteError(err)
					return
				}
				a.update(func(d *uiData) {
					_, account := a.client.Session()
					d.Connection, d.AccountID, d.AccountName = "Connected", id, account.Name
					if instances := a.client.Instances(); len(instances) > 0 {
						d.SelectedInstance = instances[0].ID
					}
				})
				if err != nil {
					a.handleRemoteError(err)
				}
				if id == "" {
					a.loadAccounts(true)
				} else {
					a.loadSelected()
				}
			})
		}
		url, err := a.client.AuthLogin()
		if err == nil && url == "" {
			connected, id, statusErr := a.client.AuthStatus()
			if statusErr == nil && connected && id != "" {
				_, statusErr = a.client.InstancesList()
			}
			if statusErr == nil && connected {
				complete(id, statusErr)
				return
			}
			err = statusErr
			if err == nil {
				err = errors.New(a.t("sign in is not complete"))
			}
		} else if err == nil {
			err = mygo.Shell.OpenExternal(url)
		}
		if err != nil {
			mygo.RunOnMain(func() {
				if a.session != session {
					return
				}
				a.update(func(d *uiData) { d.Connection = "Sign in" })
				a.handleRemoteError(err)
			})
			return
		}
		deadline := time.After(5 * time.Minute)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-deadline:
				mygo.RunOnMain(func() {
					if a.session != session {
						return
					}
					a.update(func(d *uiData) { d.Connection = "Sign in" })
					a.showError(a.t("Sign in timed out"))
				})
				return
			case <-ticker.C:
				connected, id, err := a.client.AuthStatus()
				if errors.Is(err, backend.ErrUnauthorized) {
					mygo.RunOnMain(func() {
						if a.session == session {
							a.handleRemoteError(err)
						}
					})
					return
				}
				if err != nil || !connected {
					continue
				}
				if id != "" {
					_, err = a.client.InstancesList()
				}
				complete(id, err)
				return
			}
		}
	}()
}

func (a *App) loadAccounts(autoSelect bool) {
	session := a.session
	a.run("accounts", func() error {
		accounts, err := a.client.AuthAccounts()
		if err != nil {
			return err
		}
		mygo.RunOnMain(func() {
			if a.session != session {
				return
			}
			if len(accounts) == 0 {
				a.showError(a.t("No Cloudflare accounts found"))
				return
			}
			if autoSelect && len(accounts) == 1 {
				a.selectAccount(accounts[0])
				return
			}
			a.accounts = accounts
			a.show("accounts")
		})
		return nil
	}, false)
}

func (a *App) selectAccount(account backend.Account) {
	a.session++
	session := a.session
	a.run("select:"+account.ID, func() error {
		if err := a.client.AuthSelectAccount(account); err != nil {
			return err
		}
		if _, err := a.client.InstancesList(); err != nil {
			return err
		}
		mygo.RunOnMain(func() {
			if a.session != session {
				return
			}
			a.update(func(d *uiData) {
				d.Connection, d.AccountID, d.AccountName = "Connected", account.ID, account.Name
				d.SelectedInstance, d.Path, d.SelectedFiles = "", "/", nil
				if instances := a.client.Instances(); len(instances) > 0 {
					d.SelectedInstance = instances[0].ID
				}
			})
			a.close()
			a.loadSelected()
		})
		return nil
	}, false)
}

func (a *App) handleRemoteError(err error) {
	if errors.Is(err, backend.ErrUnauthorized) {
		a.session++
		clear(a.busy)
		a.update(func(d *uiData) {
			d.Connection, d.AccountID, d.AccountName = "Sign in", "", ""
			d.SelectedInstance, d.Path, d.SelectedFiles = "", "/", nil
		})
		a.close()
		a.showError(a.t("Session expired. Sign in again."))
		a.refresh()
		return
	}
	a.showError(err.Error())
	a.refresh()
}

func (a *App) signOut(done ...func()) {
	a.session++
	a.run("signout", func() error {
		if err := a.client.AuthLogout(); err != nil {
			return err
		}
		mygo.RunOnMain(func() {
			for _, fn := range done {
				fn()
			}
			a.update(func(d *uiData) {
				d.Connection = "Sign in"
				d.AccountID = ""
				d.AccountName = ""
				d.SelectedInstance = ""
				d.Path = "/"
				d.SelectedFiles = nil
			})
		})
		return nil
	}, true)
}
