package ui

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cf-fs-desktop/internal/backend"

	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

type App struct {
	client *backend.Client
	tx     *backend.Transfers
	winCtx *native.Context

	connection *native.Signal[string]
	account    backend.Account
	accounts   []backend.Account
	session    int64

	instances        *native.Store[[]backend.Instance]
	entries          *native.Store[[]backend.File]
	dirCache         map[string][]backend.File
	selectedInstance *native.Signal[string]
	path             *native.Signal[string]
	selectedFiles    *native.Set[string]
	sort             *native.Signal[sortMode]

	dark             *native.Signal[bool]
	sidebarCollapsed *native.Signal[bool]
	transferRev      *native.Signal[int]
	lang             *native.Signal[lang]
	modal            *native.Signal[string]
	modalTargets     []backend.File
	modalErr         *native.Signal[string]
	concurrency      *native.Signal[float64]
	downloadDir      *native.Signal[string]
	pop              *native.Signal[bool]
	loading          *native.Signal[int]
	latestRelease    *native.Signal[string]
	busy             *native.Set[string]
	done             *native.Set[string]
}

type sortMode string

const (
	sortByName     sortMode = "name"
	sortBySize     sortMode = "size"
	sortByModified sortMode = "modified"
)

func New(c *backend.Client, version string) *App {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	a := &App{
		client:           c,
		connection:       native.NewSignal("Connecting"),
		instances:        native.NewStore([]backend.Instance(nil)),
		entries:          native.NewStore([]backend.File(nil)),
		dirCache:         map[string][]backend.File{},
		selectedInstance: native.NewSignal(""),
		path:             native.NewSignal("/"),
		selectedFiles:    native.NewSet[string](),
		sort:             native.NewSignal(sortByName),
		dark:             native.NewSignal(false),
		sidebarCollapsed: native.NewSignal(false),
		transferRev:      native.NewSignal(0),
		lang:             native.NewSignal(defaultLang),
		modal:            native.NewSignal(""),
		modalErr:         native.NewSignal(""),
		concurrency:      native.NewSignal(4.0),
		downloadDir:      native.NewSignal(filepath.Join(cacheDir, "cf-fs-desktop", "downloads")),
		pop:              native.NewSignal(false),
		loading:          native.NewSignal(0),
		latestRelease:    native.NewSignal(""),
		busy:             native.NewSet[string](),
		done:             native.NewSet[string](),
	}
	a.tx = backend.NewTransfers(
		func() { a.winCtx.Post(func() { a.transferRev.Update(func(n int) int { return n + 1 }) }) },
		func(err error) { a.winCtx.Post(func() { a.handleRemoteError(err) }) },
	)
	if cfgDir, err := os.UserConfigDir(); err == nil {
		if data, err := os.ReadFile(filepath.Join(cfgDir, "cf-fs-desktop", "settings.json")); err == nil {
			var cfg struct {
				Dark        bool    `json:"dark"`
				Concurrency float64 `json:"concurrency"`
				DownloadDir string  `json:"downloadDir"`
			}
			if json.Unmarshal(data, &cfg) == nil {
				a.dark.Set(cfg.Dark)
				if cfg.Concurrency >= 1 && cfg.Concurrency <= 8 {
					a.concurrency.Set(cfg.Concurrency)
					a.tx.SetMax(int(math.Round(cfg.Concurrency)))
				}
				if cfg.DownloadDir != "" {
					a.downloadDir.Set(cfg.DownloadDir)
				}
			}
		}
	}
	go func() {
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Get("https://api.github.com/repos/YuZiOuO/cf-fs-desktop/releases/latest")
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return
		}
		var rel struct {
			TagName string `json:"tag_name"`
		}
		if json.NewDecoder(resp.Body).Decode(&rel) != nil || rel.TagName == "" {
			return
		}
		if strings.TrimPrefix(rel.TagName, "v") != strings.TrimPrefix(version, "v") && a.winCtx != nil {
			a.winCtx.Post(func() { a.latestRelease.Set(rel.TagName) })
		}
	}()
	return a
}

func (a *App) instance() (backend.Instance, bool) {
	tag := a.selectedInstance.Peek()
	for _, v := range a.instances.Peek() {
		if v.Tag == tag {
			return v, true
		}
	}
	return backend.Instance{}, false
}

func (a *App) setInstances(list []backend.Instance) {
	prevList := a.instances.Peek()
	merged := make([]backend.Instance, len(list))
	for i, inst := range list {
		for _, prev := range prevList {
			if prev.Tag != inst.Tag {
				continue
			}
			inst.Username, inst.Mounts = prev.Username, prev.Mounts
			for j, d := range inst.Domains {
				for _, prior := range prev.Domains {
					if prior.Hostname == d.Hostname {
						inst.Domains[j].Certificates = prior.Certificates
					}
				}
			}
			break
		}
		merged[i] = inst
	}
	a.instances.Set(merged)
	if _, ok := a.instance(); !ok {
		if len(merged) > 0 {
			a.selectedInstance.Set(merged[0].Tag)
		} else {
			a.selectedInstance.Set("")
		}
	}
}

func (a *App) loadSelected() {
	instID, curPath, session := a.selectedInstance.Peek(), a.path.Peek(), a.session
	if instID == "" {
		return
	}
	key := strconv.FormatInt(session, 10) + ":" + instID + ":" + curPath
	if len(a.entries.Peek()) == 0 {
		if cached, ok := a.dirCache[key]; ok {
			a.entries.Set(cached)
		}
	}
	a.loading.Update(func(n int) int { return n + 1 })
	go func() {
		var (
			wg        sync.WaitGroup
			mounts    []backend.Mount
			mountsErr error
			files     []backend.File
			filesErr  error
		)
		wg.Go(func() { mounts, mountsErr = a.client.ListMounts(instID) })
		wg.Go(func() { files, filesErr = a.client.ListDir(instID, curPath) })
		wg.Wait()
		a.winCtx.Post(func() {
			a.loading.Update(func(n int) int { return max(0, n-1) })
			if a.session != session || a.selectedInstance.Peek() != instID || a.path.Peek() != curPath {
				return
			}
			if mountsErr == nil {
				next := slices.Clone(a.instances.Peek())
				for i := range next {
					if next[i].Tag == instID {
						next[i].Mounts = mounts
						break
					}
				}
				a.instances.Set(next)
			}
			if filesErr == nil {
				a.dirCache[key] = files
				a.entries.Set(files)
			}
			if mountsErr != nil {
				a.handleRemoteError(mountsErr)
				if errors.Is(mountsErr, backend.ErrUnauthorized) {
					return
				}
			}
			if filesErr != nil {
				a.handleRemoteError(filesErr)
			}
		})
	}()
}

func (a *App) show(kind string, targets ...backend.File) {
	a.modalErr.Set("")
	a.modalTargets = targets
	a.modal.Set(kind)
}

func (a *App) showError(msg string) {
	if msg == "" {
		return
	}
	if a.modal.Peek() != "" {
		a.modalErr.Set(msg)
		return
	}
	if a.winCtx != nil {
		a.winCtx.AddToast(native.Toast{Title: msg, Type: "error"})
	}
}

func (a *App) flashDone(key string) {
	a.done.Add(key)
	time.AfterFunc(1200*time.Millisecond, func() {
		a.winCtx.Post(func() { a.done.Delete(key) })
	})
}

func (a *App) run(key string, fn func() error, onDone func()) {
	if a.busy.PeekHas(key) {
		return
	}
	a.modalErr.Set("")
	a.busy.Add(key)
	go func() {
		err := fn()
		a.winCtx.Post(func() {
			a.busy.Delete(key)
			if err != nil {
				a.handleRemoteError(err)
				return
			}
			a.flashDone(key)
			if onDone != nil {
				onDone()
			}
		})
	}()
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
		if !a.done.Has(key) {
			return s.Of()
		}
		if primary {
			return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
		}
		return s.Of(s.Background(s.Palette.Success.Alpha(0.15)), s.Hover(s.Background(s.Palette.Success.Alpha(0.15))), s.TextColor(s.Palette.Success), s.BorderColor(s.Palette.Success))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 150 * time.Millisecond, Ease: native.EaseOut}})}, extra...)
	return btn.Label(label).Disabled(func() bool { return a.busy.Has(key) }).Style(attrs...).OnClick(fn).Children(func() {
		native.Show(func() bool { return a.busy.Has(key) }, func() {
			native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(spinColor))
		})
		native.Show(func() bool { return a.done.Has(key) && !a.busy.Has(key) }, func() {
			native.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(checkColor))
		}, func() {
			native.Text(label)
		})
	})
}

func (a *App) View() {
	a.winCtx = native.Current()
	native.Current().SetThemes(theme(false), theme(true))
	native.Effect(func() {
		dark, conc, dlDir := a.dark.Get(), a.concurrency.Get(), a.downloadDir.Get()
		a.winCtx.SetTheme(theme(dark))
		a.tx.SetMax(int(math.Round(conc)))
		if cfgDir, err := os.UserConfigDir(); err == nil {
			dir := filepath.Join(cfgDir, "cf-fs-desktop")
			_ = os.MkdirAll(dir, 0o755)
			data, _ := json.Marshal(struct {
				Dark        bool    `json:"dark"`
				Concurrency float64 `json:"concurrency"`
				DownloadDir string  `json:"downloadDir"`
			}{dark, conc, dlDir})
			_ = os.WriteFile(filepath.Join(dir, "settings.json"), data, 0o644)
		}
	})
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
