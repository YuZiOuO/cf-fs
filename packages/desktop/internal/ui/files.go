package ui

import (
	"cmp"
	"context"
	"mime"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/dustin/go-humanize"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) files() {
	folderOpen := native.NewSignal(false)
	dragOver := native.NewSignal(false)
	currentFiles := func() []backend.File {
		sortBy := a.sort.Get()
		out := slices.DeleteFunc(slices.Clone(a.entries.Get()), func(f backend.File) bool { return strings.HasPrefix(path.Base(f.Path), ".") })
		slices.SortStableFunc(out, func(x, y backend.File) int {
			switch {
			case x.Dir && !y.Dir:
				return -1
			case y.Dir && !x.Dir:
				return 1
			case sortBy == "size" && x.Size != y.Size:
				return cmp.Compare(x.Size, y.Size)
			case sortBy == "modified" && !x.Modified.Equal(y.Modified):
				return y.Modified.Compare(x.Modified)
			}
			return cmp.Compare(strings.ToLower(x.Path), strings.ToLower(y.Path))
		})
		return out
	}
	upload := func(folders bool, roots ...string) {
		instID, curPath := a.selectedInstance.Peek(), a.path.Peek()
		go func() {
			if len(roots) == 0 {
				title := "Upload files"
				if folders {
					title = "Upload folders"
				}
				var err error
				roots, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t(title), Directory: folders, Multiple: true})
				if err != nil {
					a.winCtx.Post(func() { a.handleRemoteError(err) })
					return
				}
			}
			if len(roots) == 0 {
				return
			}
			refreshPending := false
			queued, err := a.tx.UploadPaths(instID, curPath, folders, roots,
				func() { a.winCtx.Post(a.reload) },
				func(parent string) {
					a.winCtx.Post(func() {
						if a.selectedInstance.Peek() != instID || a.path.Peek() != parent || refreshPending {
							return
						}
						refreshPending = true
						a.winCtx.After(300*time.Millisecond, func() {
							refreshPending = false
							a.reload()
						})
					})
				},
			)
			if err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
			if queued > 0 {
				a.winCtx.Post(func() { a.pop.Set(true) })
			}
		}()
	}
	selectedItems := func() []backend.File {
		return slices.DeleteFunc(slices.Clone(a.entries.Peek()), func(e backend.File) bool { return !a.selectedFiles.PeekHas(e.Path) })
	}
	native.Column().ContextMenu(func(m *native.Menu) {
		if a.selectedInstance.Peek() == "" {
			return
		}
		m.Item(a.t("New Folder")).OnClick(func() { folderOpen.Set(true) })
		m.Item(a.t("Multiple files")).OnClick(func() { upload(false) })
		m.Item(a.t("Folders")).OnClick(func() { upload(true) })
		m.Separator()
		m.Item(a.t("Refresh files")).OnClick(a.reload)
	}).OnFileDragOver(dragOver.Set).OnFileDrop(func(paths []string) {
		dragOver.Set(false)
		if a.selectedInstance.Peek() == "" || len(paths) == 0 {
			return
		}
		pathsByDir := map[bool][]string{}
		for _, p := range paths {
			if info, err := os.Stat(p); err == nil {
				pathsByDir[info.IsDir()] = append(pathsByDir[info.IsDir()], p)
			}
		}
		for _, folders := range []bool{false, true} {
			if paths := pathsByDir[folders]; len(paths) > 0 {
				upload(folders, paths...)
			}
		}
	}).Style(s.Position(s.Relative), s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(colorBase), colorTransition).Children(func() {
		native.Show(func() bool { return len(a.instances.Get()) == 0 }, func() {
			native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				native.Icon(iconDatabase).Style(s.Size(28), s.TextColor(colorSubtle))
				native.Text(func() string {
					switch a.auth.Get().status {
					case authSignedOut:
						return a.t("Sign in to Cloudflare")
					case authConnecting:
						return a.t("Connecting...")
					default:
						return a.t("No instances yet")
					}
				}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				native.PrimaryButton("").Disabled(func() bool { return a.auth.Get().status == authConnecting }).Style(s.Margin(8, 0, 0, 0), s.Gap(6)).OnClick(func() {
					switch a.auth.Peek().status {
					case authSignedOut:
						a.signIn()
					case authConnected:
						a.setModal(&modalState{kind: modalDeploy})
					}
				}).Children(func() {
					native.Show(func() bool { return a.auth.Get().status == authConnecting }, func() { native.Spinner().Style(s.Size(12), s.TextColor(s.Palette.AccentText)) })
					native.Text(func() string {
						if st := a.auth.Get().status; st == authSignedOut || st == authConnecting {
							return a.t("Sign in with Cloudflare")
						}
						return a.t("Deploy Instance")
					})
				})
			})
		}, func() {
			native.Row().Style(s.Height(40), s.Padding(0, 16), s.Align(s.Center), s.Gap(6), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				tool := func(label string) native.Element {
					return native.Button("").Label(a.t(label)).Tooltip(a.t(label)).Style(s.Size(28, 26), s.Padding(0))
				}
				tool("Parent folder").Disabled(func() bool {
					p := a.path.Get()
					return p == "/" || p == ""
				}).OnClick(func() { a.navigate(path.Clean("/" + path.Dir(a.path.Peek()))) }).Children(func() { native.Icon(iconArrowLeft).Style(rowIconStyle) })
				a.inputPopover(tool("New folder").OnClick(func() { folderOpen.Set(!folderOpen.Peek()) }).Children(func() { native.Icon(iconFolderPlus).Style(rowIconStyle) }), folderOpen, "folder", "", native.Placement{Side: native.SideBottom, Align: s.Start}, func(name string) error { return a.client.CreateDir(a.selectedInstance.Peek(), a.path.Peek(), name) })
				uploadOpen := native.NewSignal(false)
				native.Popover(native.PrimaryButton("").Label(a.t("Upload")).Tooltip(a.t("Upload")).Style(s.Size(28, 26), s.Padding(0)).OnClick(func() { uploadOpen.Set(!uploadOpen.Peek()) }).Children(func() { native.Icon(iconUpload).Style(rowIconStyle) }), uploadOpen, func(panel native.Element) {
					panel.Style(s.Width(164), s.Padding(4), s.Gap(2), popoverPanelStyle, popoverMotion(-4))
					for _, folders := range []bool{false, true} {
						label, glyph, color := a.t("Multiple files"), iconFiles, s.Palette.TextMuted
						if folders {
							label, glyph, color = a.t("Folders"), iconFolder, s.Palette.Accent
						}
						native.Button("").Label(label).Style(s.Size(s.Fill, 28), s.Padding(0, 8), s.Gap(8), s.Justify(s.Start), s.FontSize(12), s.BorderWidth(0), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
							uploadOpen.Set(false)
							upload(folders)
						}).Children(func() {
							native.Icon(glyph).Style(rowIconStyle, s.TextColor(color))
							native.Text(label)
						})
					}
				}, native.Placement{Side: native.SideBottom, Align: s.Start})
				native.Show(func() bool { return a.selectedFiles.Len() > 0 }, func() {
					native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Box().Style(s.Width(6))
						iconButton(iconDownload, a.t("Download selected"), func() { a.downloadFiles(false, selectedItems()...) })
						iconButton(iconLink, a.t("Share selected"), func() { a.setModal(&modalState{kind: modalShare, targets: selectedItems()}) })
						iconButton(iconCopy, a.t("Copy selected"), func() { a.setModal(&modalState{kind: modalCopy, targets: selectedItems()}) })
						iconButton(iconMove, a.t("Move selected"), func() { a.setModal(&modalState{kind: modalMove, targets: selectedItems()}) })
						deleteOpen := native.NewSignal(false)
						a.deletePopover(iconButton(iconTrash, a.t("Delete selected"), func() { deleteOpen.Set(!deleteOpen.Peek()) }).Style(s.TextColor(s.Palette.Danger)), deleteOpen, "delete", native.Placement{Side: native.SideBottom, Align: s.Start}, selectedItems)
					})
				})
				native.Box().Style(s.Grow(1))
				tool("Active shares").OnClick(func() { a.setModal(&modalState{kind: modalShares}) }).Children(func() { native.Icon(iconLink).Style(rowIconStyle) })
				tool("Sort files").PopoverMenuButton(func(m *native.Menu) {
					for _, option := range []string{"name", "size", "modified"} {
						m.Item(a.t(strings.ToUpper(option[:1]) + option[1:])).Checked(a.sort.Peek() == option).OnClick(func() { a.sort.Set(option) })
					}
				}, native.PopoverMenuButtonOptions{Placement: native.Placement{Side: native.SideBottom, Align: s.End}}).Children(func() { native.Icon(iconSort).Style(rowIconStyle) })
				tool("Refresh files").OnClick(a.reload).Children(func() {
					native.Show(func() bool { return native.IsPending(func() { a.dirRes.Get(); a.mountsRes.Get() }) }, func() { native.Spinner().Style(rowIconStyle) }, func() { native.Icon(iconRefresh).Style(rowIconStyle) })
				})
			})
			native.Row().Style(s.Height(30), s.Padding(0, 16), s.Align(s.Center), s.Gap(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				allSelected := func() bool {
					n := len(currentFiles())
					return n > 0 && a.selectedFiles.Len() == n
				}
				native.ButtonBase().Label(a.t("Select all")).Tooltip(a.t("Select all")).Style(s.Size(24), s.Padding(0), s.TextColor(s.Palette.TextMuted)).OnClick(func() {
					if allSelected() {
						a.selectedFiles.Clear()
						return
					}
					for _, f := range currentFiles() {
						a.selectedFiles.Add(f.Path)
					}
				}).Children(func() {
					native.Icon(func() *native.SVG {
						if allSelected() {
							return iconChecked
						}
						return iconSquare
					}).Style(s.Size(16), s.TextColor(s.Palette.TextMuted), s.When(allSelected, s.TextColor(s.Palette.Accent)))
				})
				native.Text(a.t("NAME")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(colorSubtle))
				native.Text(a.t("SIZE")).Style(s.Width(90), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(colorSubtle))
				native.Text(a.t("MODIFIED")).Style(s.Width(116), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(colorSubtle))
				native.Box().Style(s.Width(144))
			})
			native.Show(func() bool { return len(currentFiles()) == 0 }, func() {
				native.Dynamic(func() {
					if native.IsPending(func() { a.dirRes.Get() }) {
						native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { native.Spinner().Label(a.t("Loading...")).Style(s.Size(20), s.TextColor(colorSubtle)) })
						return
					}
					native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
						if len(a.activeInstance().Mounts) == 0 {
							native.Icon(iconDatabase).Style(s.Size(28), s.TextColor(colorSubtle))
							native.Text(a.t("No storage mounted")).Style(s.FontSize(14), s.TextColor(s.Palette.Text))
							native.Text(a.t("Mount storage to start storing files.")).Style(s.FontSize(12), s.TextColor(colorSubtle))
							native.PrimaryButton(a.t("Add Mount")).Style(s.Margin(8, 0, 0, 0)).OnClick(func() { a.setModal(&modalState{kind: modalMounts}) })
							return
						}
						native.Icon(iconFolder).Style(s.Size(28), s.TextColor(colorSubtle))
						native.Text(a.t("This folder is empty")).Style(s.FontSize(14), s.TextColor(s.Palette.Text))
						native.Text(a.t("Add a folder or upload a file to get started.")).Style(s.FontSize(12), s.TextColor(colorSubtle))
						native.Row().Style(s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
							native.Button(a.t("New Folder")).OnClick(func() { folderOpen.Set(true) })
							native.PrimaryButton(a.t("Upload")).OnClick(func() { upload(false) })
						})
					})
				})
			}, func() {
				native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					native.Column().Style(s.Padding(8, 12), s.Gap(2)).Children(func() { native.ForStore(currentFiles, func(f backend.File) string { return f.Path }, a.fileRow) })
				})
			})
		})
		native.Show(func() bool { return dragOver.Get() && a.selectedInstance.Get() != "" }, func() {
			native.Column().Style(s.Position(s.Absolute), s.Insets(8), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Background(s.Palette.Accent.Alpha(0.08)), s.BorderWidth(2), s.BorderColor(s.Palette.Accent)).Children(func() {
				native.Icon(iconUpload).Style(s.Size(28), s.TextColor(s.Palette.Accent))
				native.Text(a.t("Drop to upload")).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent))
			})
		})
	})
}

func (a *App) fileRow(f *native.Store[backend.File]) {
	selected := func() bool { return a.selectedFiles.Has(f.Get().Path) }
	hovered, renameOpen, deleteOpen := native.NewSignal(false), native.NewSignal(false), native.NewSignal(false)
	rowTargets := func() []backend.File {
		item := f.Peek()
		if a.selectedFiles.PeekHas(item.Path) && a.selectedFiles.PeekLen() > 1 {
			if out := slices.DeleteFunc(slices.Clone(a.entries.Peek()), func(e backend.File) bool { return !a.selectedFiles.PeekHas(e.Path) }); len(out) > 0 {
				return out
			}
		}
		return []backend.File{item}
	}
	previewable := func(p string) bool {
		ct := mime.TypeByExtension(path.Ext(p))
		return strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "text/") ||
			strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") ||
			ct == "application/pdf" || strings.HasPrefix(ct, "application/json")
	}
	preview := func(item backend.File) {
		inst := native.Untrack(a.activeInstance)
		if inst.Tag == "" {
			return
		}
		go func() {
			var previewURL string
			local := filepath.Join(a.downloadDir.Peek(), inst.Tag, filepath.FromSlash(strings.TrimPrefix(item.Path, "/")))
			if !item.Dir {
				if info, err := os.Stat(local); err == nil && info.Size() == item.Size && !info.ModTime().Before(item.Modified) {
					previewURL = "file:///" + strings.TrimPrefix(filepath.ToSlash(local), "/")
				}
			}
			if previewURL == "" {
				var err error
				previewURL, err = a.client.CreateShare(inst, []backend.File{item}, 3600, true)
				if err != nil {
					a.winCtx.Post(func() { a.handleRemoteError(err) })
					return
				}
			}
			a.winCtx.Post(func() {
				wvSig := native.NewSignal[*mygo.WebView](nil)
				win := mygo.NewWindow(mygo.WindowOptions{
					Title: path.Base(item.Path), Width: 900, Height: 640, MinWidth: 520, MinHeight: 400,
					TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 38,
					Content: native.View(func() {
						native.Current().SetTheme(theme(a.dark.Peek()))
						native.Column().Style(s.Size(s.Fill), s.Background(colorBase)).Children(func() {
							bar := native.Current().TitleBar()
							native.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
								b := bar.Get()
								return s.Of(s.Height(max(float32(38), b.Height)), s.Padding(0, max(float32(12), b.Right+8), 0, max(float32(12), b.Left+8)))
							}), s.Align(s.Center), s.Gap(8), s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
								native.Text(path.Base(item.Path)).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
								iconButton(iconDownload, a.t("Download"), func() { a.downloadFiles(false, item) }).Style(s.Size(26))
							})
							native.Show(func() bool { return wvSig.Get() != nil }, func() { native.WebView(wvSig.Get()).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)) })
						})
					}),
				})
				if wv, err := win.NewWebView(mygo.WebViewOptions{URL: previewURL}); err == nil {
					wvSig.Set(wv)
				}
			})
		}()
	}
	native.Row().ContextMenu(func(m *native.Menu) {
		targets := rowTargets()
		if len(targets) == 1 && !targets[0].Dir && previewable(targets[0].Path) {
			m.Item(a.t("Preview")).OnClick(func() { preview(targets[0]) })
		}
		m.Item(a.t("Download")).OnClick(func() { a.downloadFiles(false, targets...) })
		m.Item(a.t("Save as...")).OnClick(func() { a.downloadFiles(true, targets...) })
		m.Item(a.t("Share")).OnClick(func() { a.setModal(&modalState{kind: modalShare, targets: targets}) })
		m.Separator()
		if len(targets) == 1 {
			m.Item(a.t("Rename")).OnClick(func() { renameOpen.Set(true) })
		}
		m.Item(a.t("Copy")).OnClick(func() { a.setModal(&modalState{kind: modalCopy, targets: targets}) })
		m.Item(a.t("Move")).OnClick(func() { a.setModal(&modalState{kind: modalMove, targets: targets}) })
		m.Separator()
		m.Item(a.t("Delete")).Danger().OnClick(func() { deleteOpen.Set(true) })
	}).OnHover(hovered.Set).Style(s.Height(34), s.Padding(0, 4), s.Align(s.Center), s.Gap(4), s.Radius(6), s.Background(s.Transparent), s.When(selected, s.Background(colorChosen)), s.Hover(s.Background(s.Palette.SurfaceHover)), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 100 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ButtonBase().Label(a.t("Select %s", path.Base(f.Peek().Path))).Tooltip(a.t("Select")).Style(s.Size(24), s.Padding(0), s.TextColor(s.Palette.TextMuted)).OnClick(func() { a.selectedFiles.Toggle(f.Peek().Path) }).Children(func() {
			native.Icon(func() *native.SVG {
				if selected() {
					return iconChecked
				}
				return iconSquare
			}).Style(s.Size(16), s.TextColor(s.Palette.TextMuted), s.When(selected, s.TextColor(s.Palette.Accent)))
		})
		native.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.Align(s.Center), s.Gap(8)).OnPointer(func(ev native.PointerEvent) {
			if ev.Kind != native.PointerRelease || ev.Button != 0 {
				return
			}
			item := f.Peek()
			if ev.Clicks >= 2 {
				if item.Dir {
					a.navigate(path.Clean("/" + item.Path))
				} else if previewable(item.Path) {
					preview(item)
				} else {
					a.downloadFiles(false, item)
				}
				return
			}
			if ev.Mods&native.Cmd != 0 || ev.Mods&native.Ctrl != 0 {
				a.selectedFiles.Toggle(item.Path)
			} else {
				a.selectedFiles.Replace(item.Path)
			}
		}).Children(func() {
			glyph, color := iconFile, s.Palette.TextMuted
			if item := f.Peek(); item.Dir {
				glyph, color = iconFolder, s.Palette.Accent
			} else {
				ct := mime.TypeByExtension(path.Ext(item.Path))
				for _, rule := range []struct {
					matches bool
					icon    *native.SVG
					color   s.Color
				}{
					{strings.HasPrefix(ct, "image/"), iconImage, color},
					{strings.HasPrefix(ct, "video/"), iconVideo, color},
					{strings.HasPrefix(ct, "audio/"), iconAudio, color},
					{strings.Contains(ct, "epub"), iconBook, s.Palette.Warning},
					{strings.Contains(ct, "zip") || strings.Contains(ct, "tar") || strings.Contains(ct, "compressed") || strings.Contains(ct, "archive"), iconArchive, color},
					{strings.Contains(ct, "spreadsheet") || strings.Contains(ct, "excel") || strings.HasPrefix(ct, "text/csv"), iconSheet, s.Palette.Success},
					{strings.Contains(ct, "presentation") || strings.Contains(ct, "powerpoint"), iconSlides, s.Palette.Warning},
					{strings.Contains(ct, "wordprocessingml") || strings.Contains(ct, "msword"), iconWord, s.Palette.Accent},
					{ct == "application/pdf", iconPDF, s.Palette.Danger},
					{strings.Contains(ct, "json") || strings.Contains(ct, "javascript") || strings.Contains(ct, "xml") || strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "text/css"), iconCode, color},
				} {
					if rule.matches {
						glyph, color = rule.icon, rule.color
						break
					}
				}
			}
			native.Icon(glyph).Style(s.Size(16), s.TextColor(color))
			native.Text(func() string { return path.Base(f.Get().Path) }).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.MinWidth(0))
			if f.Peek().Dir {
				native.Dynamic(func() {
					for _, m := range a.activeInstance().Mounts {
						if m.Path == f.Peek().Path {
							var c s.Color
							switch strings.ToUpper(m.Kind) {
							case "R2":
								c = s.Hex("#F38020")
							case "S3":
								c = s.Hex("#0D9488")
							case "AZURE":
								c = s.Hex("#0078D4")
							}
							native.Text(m.Kind).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(c), s.Padding(2, 5), s.Radius(8), s.Background(c.Alpha(0.12)))
						}
					}
				})
			}
		})
		native.Text(func() string {
			v := f.Get()
			if v.Dir {
				return "—"
			}
			return humanize.IBytes(uint64(max(0, v.Size)))
		}).Style(s.Width(90), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		native.Text(func() string { return f.Get().Modified.Format(a.t("Jan 2, 2006")) }).Style(s.Width(116), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		native.Row().Style(s.Width(144), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			native.Show(func() bool {
				p := f.Peek().Path
				return hovered.Get() || renameOpen.Get() || deleteOpen.Get() || a.busy.Has("delete:"+p)
			}, func() {
				native.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
					native.Dynamic(func() {
						a.transferRev.Get()
						item := f.Peek()
						if !item.Dir {
							local := filepath.Join(a.downloadDir.Get(), item.InstanceID, filepath.FromSlash(strings.TrimPrefix(item.Path, "/")))
							if info, err := os.Stat(local); err == nil && info.Size() == item.Size && !info.ModTime().Before(item.Modified) {
								iconButton(iconFolder, a.t("Open folder"), func() {
									if err := mygo.Shell.OpenExternal(filepath.Dir(local)); err != nil {
										a.showError(err.Error())
									}
								}).Style(s.Size(22), s.TextColor(s.Palette.Success))
								return
							}
						}
						iconButton(iconDownload, a.t("Download"), func() { a.downloadFiles(false, item) }).Style(s.Size(22))
					})
					iconButton(iconLink, a.t("Share"), func() { a.setModal(&modalState{kind: modalShare, targets: []backend.File{f.Peek()}}) }).Style(s.Size(22))
					a.inputPopover(iconButton(iconPencil, a.t("Rename"), func() { renameOpen.Set(!renameOpen.Peek()) }).Style(s.Size(22)), renameOpen, "rename:"+f.Peek().Path, path.Base(f.Peek().Path), native.Placement{Side: native.SideBottom, Align: s.End}, func(name string) error {
						item := f.Peek()
						return a.client.Rename(item.InstanceID, item.Path, name)
					})
					iconButton(iconCopy, a.t("Copy"), func() { a.setModal(&modalState{kind: modalCopy, targets: []backend.File{f.Peek()}}) }).Style(s.Size(22))
					iconButton(iconMove, a.t("Move"), func() { a.setModal(&modalState{kind: modalMove, targets: []backend.File{f.Peek()}}) }).Style(s.Size(22))
					a.deletePopover(iconButton(iconTrash, a.t("Delete"), func() { deleteOpen.Set(!deleteOpen.Peek()) }).Style(s.Size(22), s.TextColor(s.Palette.Danger)), deleteOpen, "delete:"+f.Peek().Path, native.Placement{Side: native.SideBottom, Align: s.End}, rowTargets)
				})
			})
		})
	})
}

func (a *App) deletePopover(anchor native.Element, open *native.Signal[bool], key string, place native.Placement, getTargets func() []backend.File) {
	native.Popover(anchor, open, func(panel native.Element) {
		panel.Style(s.Padding(6), popoverPanelStyle, popoverMotion(-4))
		targets := getTargets()
		label := a.t("Delete")
		if len(targets) > 1 {
			label = label + " " + strconv.Itoa(len(targets))
		}
		a.actionButton(true, key, label, func() {
			a.runTask(key, func() error { return a.client.Delete(a.selectedInstance.Peek(), targets) }, func() {
				open.Set(false)
				a.selectedFiles.Clear()
				next := slices.DeleteFunc(slices.Clone(a.entries.Peek()), func(f backend.File) bool {
					return slices.ContainsFunc(targets, func(t backend.File) bool { return t.Path == f.Path })
				})
				a.dirCache[struct {
					session    int64
					inst, path string
				}{a.session.Peek(), a.selectedInstance.Peek(), a.path.Peek()}] = next
				a.entries.Set(next)
			})
		}, s.Height(28), s.Padding(0, 12), s.FontSize(12), s.Background(s.Palette.Danger))
	}, place)
}

func (a *App) inputPopover(anchor native.Element, open *native.Signal[bool], key, initial string, place native.Placement, submit func(string) error) {
	native.Popover(anchor, open, func(panel native.Element) {
		val := native.NewSignal(initial)
		errMsg := native.NewSignal("")
		runSubmit := func() {
			v := strings.TrimSpace(val.Peek())
			if v != "" {
				a.runTask(key, func() error { return submit(v) }, func() {
					a.reload()
					a.winCtx.After(450*time.Millisecond, func() { open.Set(false) })
				}, errMsg)
			}
		}
		panel.Style(s.Width(240), s.Padding(8), s.Gap(6), popoverPanelStyle, popoverMotion(-4))
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.TextInput(val).OnSubmit(runSubmit).AutoFocus().Style(s.Grow(1), s.Height(28), s.FontSize(12))
			native.PrimaryButton("").Label(a.t("Confirm")).Tooltip(a.t("Confirm")).Disabled(func() bool { return a.busy.Has(key) }).Style(s.Size(28), s.Padding(0), s.When(func() bool { return a.done.Has(key) }, s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success)), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).OnClick(runSubmit).Children(func() {
				native.Show(func() bool { return a.busy.Has(key) }, func() { native.Spinner().Style(s.Size(12), s.TextColor(s.Palette.AccentText)) }, func() { native.Icon(iconCheck).Style(rowIconStyle) })
			})
		})
		native.Show(func() bool { return errMsg.Get() != "" }, func() {
			native.Row().Style(s.Padding(6, 8), s.Radius(5), s.Gap(6), s.Align(s.Center), s.Background(s.Palette.Danger.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.3))).Children(func() {
				native.Icon(iconAlert).Style(s.Size(12), s.NoShrink(true), s.TextColor(s.Palette.Danger))
				native.Text(errMsg.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(s.Palette.Danger))
			})
		})
	}, place)
}

func (a *App) downloadFiles(saveAs bool, files ...backend.File) {
	hasDir := slices.ContainsFunc(files, func(f backend.File) bool { return f.Dir })
	go func() {
		fail := func(err error) { a.winCtx.Post(func() { a.handleRemoteError(err) }) }
		var destRoot string
		if saveAs && hasDir {
			roots, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Save to folder"), Directory: true})
			if err != nil {
				fail(err)
				return
			}
			if len(roots) == 0 || roots[0] == "" {
				return
			}
			destRoot = roots[0]
		}
		dlDir := a.downloadDir.Peek()
		targets := make([]backend.DownloadTarget, 0, len(files))
		for _, file := range files {
			base := path.Base(file.Path)
			local := filepath.Join(dlDir, file.InstanceID, filepath.FromSlash(strings.TrimPrefix(file.Path, "/")))
			if saveAs && hasDir {
				local = filepath.Join(destRoot, base)
			} else if saveAs {
				picked, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("Save file"), DefaultPath: base})
				if err != nil {
					fail(err)
					return
				}
				if picked == "" {
					continue
				}
				local = picked
			}
			targets = append(targets, backend.DownloadTarget{File: file, LocalPath: local})
		}
		if err := a.tx.DownloadFiles(context.Background(), targets, func() { a.winCtx.Post(func() { a.pop.Set(true) }) }); err != nil {
			fail(err)
		}
	}()
}
