package ui

import (
	"errors"
	"math"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

type App struct {
	client *backend.Client
	tx     *backend.Transfers
	winCtx *native.Context

	connection string
	account    backend.Account
	accounts   []backend.Account
	session    int64

	instances        []backend.Instance
	entries          []backend.File
	selectedInstance string
	path             string
	selectedFiles    []string
	sort             sortMode

	theme            themeMode
	sidebarCollapsed bool
	rev              *native.Signal[int]
	transferRev      *native.Signal[int]
	lang             *native.Signal[lang]
	modal            *native.Signal[string]
	modalTargets     []backend.File
	modalErr         *native.Signal[string]
	concurrency      *native.Signal[float64]
	pop              *native.Signal[bool]
	loading          *native.Signal[int]
	actions          map[string]string
}

type sortMode string

const (
	sortByName     sortMode = "name"
	sortBySize     sortMode = "size"
	sortByModified sortMode = "modified"
)

func New(c *backend.Client) *App {
	a := &App{
		client:      c,
		path:        "/",
		sort:        sortByName,
		theme:       lightTheme,
		connection:  "Connecting",
		rev:         native.NewSignal(0),
		transferRev: native.NewSignal(0),
		lang:        native.NewSignal(defaultLang),
		modal:       native.NewSignal(""),
		modalErr:    native.NewSignal(""),
		concurrency: native.NewSignal(2.0),
		pop:         native.NewSignal(false),
		loading:     native.NewSignal(0),
		actions:     map[string]string{},
	}
	a.tx = backend.NewTransfers(
		func() { mygo.RunOnMain(func() { a.transferRev.Update(func(n int) int { return n + 1 }) }) },
		func(err error) { mygo.RunOnMain(func() { a.handleRemoteError(err) }) },
	)
	return a
}

func (a *App) instance() (backend.Instance, bool) {
	for _, v := range a.instances {
		if v.Tag == a.selectedInstance {
			return v, true
		}
	}
	return backend.Instance{}, false
}

func (a *App) setInstances(list []backend.Instance) {
	merged := make([]backend.Instance, len(list))
	for i, inst := range list {
		for _, prev := range a.instances {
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
	a.instances = merged
	if _, ok := a.instance(); !ok {
		a.selectedInstance = ""
		if len(a.instances) > 0 {
			a.selectedInstance = a.instances[0].Tag
		}
	}
}

func (a *App) loadSelected() {
	instID, curPath, session := a.selectedInstance, a.path, a.session
	if instID == "" {
		return
	}
	a.loading.Update(func(n int) int { return n + 1 })
	go func() {
		mounts, mountsErr := a.client.ListMounts(instID)
		var files []backend.File
		var filesErr error
		if !errors.Is(mountsErr, backend.ErrUnauthorized) {
			files, filesErr = a.client.ListDir(instID, curPath)
		}
		mygo.RunOnMain(func() {
			a.loading.Update(func(n int) int { return max(0, n-1) })
			if a.session != session || a.selectedInstance != instID || a.path != curPath {
				return
			}
			if mountsErr == nil {
				for i := range a.instances {
					if a.instances[i].Tag == instID {
						a.instances[i].Mounts = mounts
						break
					}
				}
			}
			if filesErr == nil {
				a.entries = files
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
	a.actions[key] = "done"
	a.refresh()
	time.AfterFunc(1200*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if a.actions[key] == "done" {
				delete(a.actions, key)
				a.refresh()
			}
		})
	})
}

func (a *App) run(key string, fn func() error, onDone func()) {
	if a.actions[key] == "busy" {
		return
	}
	a.modalErr.Set("")
	a.actions[key] = "busy"
	a.refresh()
	go func() {
		err := fn()
		mygo.RunOnMain(func() {
			delete(a.actions, key)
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
		a.rev.Get()
		if a.actions[key] != "done" {
			return s.Of()
		}
		if primary {
			return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
		}
		return s.Of(s.Background(s.Palette.Success.Alpha(0.15)), s.Hover(s.Background(s.Palette.Success.Alpha(0.15))), s.TextColor(s.Palette.Success), s.BorderColor(s.Palette.Success))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 150 * time.Millisecond, Ease: native.EaseOut}})}, extra...)
	return btn.Label(label).Disabled(func() bool { a.rev.Get(); return a.actions[key] == "busy" }).Style(attrs...).OnClick(fn).Children(func() {
		native.Show(func() bool { a.rev.Get(); return a.actions[key] == "busy" }, func() {
			native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(spinColor))
		})
		native.Show(func() bool { a.rev.Get(); return a.actions[key] == "done" }, func() {
			native.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(checkColor))
		}, func() {
			native.Text(label)
		})
	})
}

func (a *App) View() {
	a.winCtx = native.Current()
	native.Watch(a.concurrency.Get, func(v, _ float64) { a.tx.SetMax(int(math.Round(v))) })
	native.Current().SetThemes(theme(lightTheme), theme(darkTheme))
	native.Current().SetTheme(theme(a.theme))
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
