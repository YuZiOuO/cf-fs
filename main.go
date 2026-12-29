package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"
	"cf-fs-desktop/internal/rpc"
	"cf-fs-desktop/internal/ui"

	"github.com/dustin/go-humanize"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

var version = "dev"

func main() {
	var manager *rpc.Sidecar
	defer func() { _ = manager.Close() }()

	newApp := func(sc *rpc.Sidecar) *ui.App {
		manager = sc
		c := backend.New(sc.Client)
		c.Version = sc.Version
		return ui.New(c, version)
	}

	var content func()
	if sc, err := rpc.Start(); err == nil {
		content = newApp(sc).View
	} else if !errors.Is(err, rpc.ErrBunNotFound) {
		log.Fatalf("start cf-fs sidecar: %v", err)
	} else {
		ready := native.NewSignal[*ui.App](nil)
		content = func() {
			winCtx := native.Current()
			busy := native.NewSignal(false)
			progress := native.NewSignal([2]int64{})
			errMsg := native.NewSignal("")
			tr := func(en, cn string) string {
				if strings.HasPrefix(strings.ToLower(winCtx.Locale()), "zh") {
					return cn
				}
				return en
			}
			native.DynamicOn(ready.Get, func(app *ui.App) {
				if app != nil {
					app.View()
					return
				}
				native.Column().Style(s.Size(s.Fill), s.Background(s.Palette.Background)).Children(func() {
					native.Row().DragWindow().Style(s.Width(s.Fill), s.Height(38))
					native.Column().Style(s.Grow(1), s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						native.Text(func() string {
							if busy.Get() {
								return tr("Downloading runtime...", "正在下载运行环境...")
							}
							return tr("Runtime required", "需要运行环境")
						}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						native.Show(func() bool { return busy.Get() && progress.Get()[1] > 0 }, func() {
							native.Box().Style(s.Size(240, 6), s.Radius(3), s.Background(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
								native.Box().Style(s.Dynamic(func() s.Attr {
									p := progress.Get()
									return s.Size(240*min(float32(1), float32(p[0])/max(float32(1), float32(p[1]))), 6)
								}), s.Radius(3), s.Background(s.Palette.Accent))
							})
							native.Text(func() string {
								p := progress.Get()
								return fmt.Sprintf("%s / %s", humanize.Bytes(uint64(p[0])), humanize.Bytes(uint64(p[1])))
							}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
						native.Show(func() bool { return errMsg.Get() != "" }, func() {
							native.Text(errMsg.Get).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
						})
						native.PrimaryButton("").Disabled(busy.Get).Style(s.Margin(8, 0, 0, 0), s.Gap(6)).OnClick(func() {
							busy.Set(true)
							progress.Set([2]int64{})
							errMsg.Set("")
							go func() {
								var last time.Time
								err := rpc.DownloadBun(func(done, total int64) {
									if now := time.Now(); now.Sub(last) >= 80*time.Millisecond || done == total {
										last = now
										winCtx.Post(func() { progress.Set([2]int64{done, total}) })
									}
								})
								var sc *rpc.Sidecar
								if err == nil {
									sc, err = rpc.Start()
								}
								winCtx.Post(func() {
									busy.Set(false)
									if err != nil {
										errMsg.Set(err.Error())
										return
									}
									ready.Set(newApp(sc))
								})
							}()
						}).Children(func() {
							native.Show(busy.Get, func() { native.Spinner().Style(s.Size(12), s.TextColor(s.Palette.AccentText)) })
							native.Text(tr("Download runtime", "下载运行环境"))
						})
					})
				})
			})
		}
	}

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "cf-fs", Width: 980, Height: 640, MinWidth: 760, MinHeight: 520, TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 38, Content: native.View(content)})
	})
	if err := mygo.App.Run(); err != nil {
		_ = manager.Close()
		log.Fatal(err)
	}
}
