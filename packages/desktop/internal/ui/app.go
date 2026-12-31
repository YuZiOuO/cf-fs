package ui

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

type authKind uint8

const (
	authConnecting authKind = iota
	authSignedOut
	authConnected
)

type authState struct {
	status  authKind
	account backend.Account
}

type modalKind uint8

const (
	modalAccounts modalKind = iota + 1
	modalMounts
	modalDomains
	modalAccess
	modalDestroy
	modalShare
	modalShares
	modalDeploy
	modalUpdate
	modalCopy
	modalMove
)

type modalState struct {
	kind     modalKind
	targets  []backend.File
	accounts []backend.Account
}

type settingsState struct {
	Dark        bool    `json:"dark"`
	Concurrency float64 `json:"concurrency"`
	DownloadDir string  `json:"downloadDir"`
}

type App struct {
	client       *backend.Client
	tx           *backend.Transfers
	winCtx       *native.Context
	settingsPath string
	version      string

	auth    *native.Signal[authState]
	session *native.Signal[int64]

	instances *native.Store[[]backend.Instance]
	entries   *native.Store[[]backend.File]
	dirCache  map[struct {
		session    int64
		inst, path string
	}][]backend.File
	dirRes                      *native.Async[[]backend.File]
	mountsRes                   *native.Async[[]backend.Mount]
	selectedInstance, path      *native.Signal[string]
	selectedFiles, busy, done   *native.Set[string]
	sort                        *native.Signal[string]
	dark, sidebarCollapsed, pop *native.Signal[bool]
	transferRev, refreshRev     *native.Signal[int]
	lang, modalErr              *native.Signal[string]
	downloadDir, latestRelease  *native.Signal[string]
	modal                       *native.Signal[*modalState]
	concurrency                 *native.Signal[float64]
}

func New(c *backend.Client, version string) *App {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	a := &App{
		client: c, version: version, auth: native.NewSignal(authState{status: authConnecting}),
		session:   native.NewSignal(int64(0)),
		instances: native.NewStore([]backend.Instance(nil)),
		entries:   native.NewStore([]backend.File(nil)),
		dirCache: map[struct {
			session    int64
			inst, path string
		}][]backend.File{},
		selectedInstance: native.NewSignal(""), path: native.NewSignal("/"),
		selectedFiles: native.NewSet[string](), sort: native.NewSignal("name"),
		dark: native.NewSignal(false), sidebarCollapsed: native.NewSignal(false),
		transferRev: native.NewSignal(0), refreshRev: native.NewSignal(0),
		pop:   native.NewSignal(false),
		modal: native.NewSignal[*modalState](nil), modalErr: native.NewSignal(""),
		concurrency:   native.NewSignal(4.0),
		downloadDir:   native.NewSignal(filepath.Join(cacheDir, "cf-fs-desktop", "downloads")),
		latestRelease: native.NewSignal(""),
		busy:          native.NewSet[string](), done: native.NewSet[string](),
	}
	a.tx = backend.NewTransfers(c,
		func() { a.winCtx.Post(func() { a.transferRev.Update(func(n int) int { return n + 1 }) }) },
		func(err error) { a.winCtx.Post(func() { a.handleRemoteError(err) }) },
	)
	if cfgDir, err := os.UserConfigDir(); err == nil {
		a.settingsPath = filepath.Join(cfgDir, "cf-fs-desktop", "settings.json")
		var cfg settingsState
		if data, err := os.ReadFile(a.settingsPath); err == nil && json.Unmarshal(data, &cfg) == nil {
			a.dark.Set(cfg.Dark)
			if cfg.Concurrency >= 1 && cfg.Concurrency <= 8 {
				a.concurrency.Set(cfg.Concurrency)
				a.tx.SetMaxConcurrency(int(math.Round(cfg.Concurrency)))
			}
			if cfg.DownloadDir != "" {
				a.downloadDir.Set(cfg.DownloadDir)
			}
		}
	}
	return a
}

func (a *App) activeInstance() backend.Instance {
	tag := a.selectedInstance.Get()
	for _, inst := range a.instances.Get() {
		if inst.Tag == tag {
			return inst
		}
	}
	return backend.Instance{}
}

func (a *App) navigate(dest string) {
	a.path.Set(dest)
	a.selectedFiles.Clear()
	a.entries.Set(a.dirCache[struct {
		session    int64
		inst, path string
	}{a.session.Peek(), a.selectedInstance.Peek(), dest}])
}

func (a *App) switchInstance(tag string) {
	a.selectedInstance.Set(tag)
	a.navigate("/")
}

func (a *App) setInstances(list []backend.Instance) {
	previous := make(map[string]backend.Instance, len(a.instances.Peek()))
	for _, inst := range a.instances.Peek() {
		previous[inst.Tag] = inst
	}
	for i, inst := range list {
		if prev, ok := previous[inst.Tag]; ok {
			inst.Username, inst.Mounts = prev.Username, prev.Mounts
			list[i] = inst
		}
	}
	a.instances.Set(list)
	if len(list) == 0 {
		a.selectedInstance.Set("")
	} else if native.Untrack(a.activeInstance).Tag == "" {
		a.selectedInstance.Set(list[0].Tag)
	}
}

func (a *App) reload() {
	if a.selectedInstance.Peek() != "" {
		a.refreshRev.Update(func(n int) int { return n + 1 })
	}
}

func (a *App) setModal(spec *modalState) {
	a.modalErr.Set("")
	a.modal.Set(spec)
}

func (a *App) showError(msg string) {
	if msg == "" {
		return
	}
	if a.modal.Peek() != nil {
		a.modalErr.Set(msg)
		return
	}
	if a.winCtx != nil {
		a.winCtx.AddToast(native.Toast{Title: msg, Type: "error"})
	}
}

func (a *App) runTask(key string, fn func() error, onDone func(), inlineError ...*native.Signal[string]) {
	if a.busy.PeekHas(key) {
		return
	}
	message, fail := a.modalErr, a.handleRemoteError
	if len(inlineError) > 0 {
		message = inlineError[0]
		fail = func(err error) { message.Set(err.Error()) }
	}
	message.Set("")
	a.busy.Add(key)
	go func() {
		err := fn()
		a.winCtx.Post(func() {
			a.busy.Delete(key)
			if err != nil {
				fail(err)
				return
			}
			a.done.Add(key)
			a.winCtx.After(1200*time.Millisecond, func() { a.done.Delete(key) })
			onDone()
		})
	}()
}

func (a *App) actionButton(primary bool, key, label string, fn func(), extra ...s.Attr) native.Element {
	button := native.Button[string]
	spinColor, checkColor := s.Palette.TextMuted, s.Palette.Success
	bg := s.Palette.Success.Alpha(0.15)
	text := s.TextColor(s.Palette.Success)
	if primary {
		button = native.PrimaryButton[string]
		spinColor, checkColor = s.Palette.AccentText, s.Palette.AccentText
		bg, text = s.Palette.Success, s.Of()
	}
	attrs := append([]s.Attr{s.Gap(6), s.When(func() bool { return a.done.Has(key) }, s.Background(bg), s.Hover(s.Background(bg)), s.BorderColor(s.Palette.Success), text), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 150 * time.Millisecond, Ease: native.EaseOut}})}, extra...)
	return button("").Label(label).Disabled(func() bool { return a.busy.Has(key) }).Style(attrs...).OnClick(fn).Children(func() {
		native.Show(func() bool { return a.busy.Has(key) }, func() { native.Spinner().Style(s.Size(12), s.TextColor(spinColor)) })
		native.Show(func() bool { return a.done.Has(key) && !a.busy.Has(key) }, func() { native.Icon(iconCheck).Style(rowIconStyle, s.TextColor(checkColor)) }, func() { native.Text(label) })
	})
}

func (a *App) View() {
	a.winCtx = native.Current()
	if a.lang == nil {
		lang := "en"
		if strings.HasPrefix(strings.ToLower(a.winCtx.Locale()), "zh") {
			lang = "zh"
		}
		a.lang = native.NewSignal(lang)
	}
	a.winCtx.SetThemes(theme(false), theme(true))
	native.Effect(func() {
		dark, conc, dlDir := a.dark.Get(), a.concurrency.Get(), a.downloadDir.Get()
		a.winCtx.SetTheme(theme(dark))
		a.tx.SetMaxConcurrency(int(math.Round(conc)))
		if a.settingsPath != "" {
			_ = os.MkdirAll(filepath.Dir(a.settingsPath), 0o755)
			data, _ := json.Marshal(settingsState{dark, conc, dlDir})
			_ = os.WriteFile(a.settingsPath, data, 0o644)
		}
	})
	type dirKey struct {
		session int64
		inst    string
		path    string
		rev     int
	}
	a.dirRes = native.NewAsync(func() dirKey {
		return dirKey{a.session.Get(), a.selectedInstance.Get(), a.path.Get(), a.refreshRev.Get()}
	}, func(ctx context.Context, k dirKey) ([]backend.File, error) {
		if k.inst == "" {
			return nil, nil
		}
		files, err := a.client.ListDir(ctx, k.inst, k.path)
		if err != nil {
			if ctx.Err() == nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
			}
			return nil, nil
		}
		return files, nil
	})
	type mountsKey struct {
		session int64
		inst    string
		rev     int
	}
	a.mountsRes = native.NewAsync(func() mountsKey {
		return mountsKey{a.session.Get(), a.selectedInstance.Get(), a.refreshRev.Get()}
	}, func(ctx context.Context, k mountsKey) ([]backend.Mount, error) {
		if k.inst == "" {
			return nil, nil
		}
		mounts, err := a.client.ListMounts(ctx, k.inst)
		if err != nil {
			if ctx.Err() == nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
			}
			return nil, nil
		}
		return mounts, nil
	})
	native.WatchFunc(a.dirRes.Get, func(files, _ []backend.File) {
		inst := a.selectedInstance.Peek()
		if inst == "" || files == nil {
			return
		}
		a.dirCache[struct {
			session    int64
			inst, path string
		}{a.session.Peek(), inst, a.path.Peek()}] = files
		a.entries.Set(files)
	}, nil)
	native.WatchFunc(a.mountsRes.Get, func(mounts, _ []backend.Mount) {
		inst := a.selectedInstance.Peek()
		if inst == "" || mounts == nil {
			return
		}
		a.instances.Update(func(list *[]backend.Instance) {
			for i, item := range *list {
				if item.Tag == inst {
					(*list)[i].Mounts = mounts
					return
				}
			}
		})
	}, nil)
	a.restoreAuth()
	go func() {
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Get("https://api.github.com/repos/YuZiOuO/cf-fs-desktop/releases/latest")
		if err != nil {
			return
		}
		defer resp.Body.Close()
		var rel struct {
			TagName string `json:"tag_name"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&rel) != nil || rel.TagName == "" {
			return
		}
		if strings.TrimPrefix(rel.TagName, "v") != strings.TrimPrefix(a.version, "v") {
			a.winCtx.Post(func() { a.latestRelease.Set(rel.TagName) })
		}
	}()
	native.DynamicOn(a.lang.Get, func(_ string) {
		native.Column().Style(s.Size(s.Fill), s.Background(s.Palette.Background), colorTransition).Children(func() {
			a.titlebar()
			native.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() { a.sidebar(); a.files() })
			a.transfers()
		})
		a.modals()
	})
}
