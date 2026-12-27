package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/dustin/go-humanize"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/ui"
)

func (a *App) files() {
	native.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Dynamic(func() s.Attr { a.rev.Get(); return s.Background(colors(a.snap().Theme).base) }), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.Show(func() bool { a.rev.Get(); return len(a.snap().Instances) == 0 }, func() {
			native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				native.Icon(iconDatabase).Style(s.Width(28), s.Height(28), s.TextColor(liveColors.subtle))
				native.Text(func() string {
					a.rev.Get()
					if a.snap().Connection == "Sign in" {
						return a.t("Sign in to Cloudflare")
					}
					if a.snap().Connection == "Connecting" {
						return a.t("Connecting...")
					}
					return a.t("No instances yet")
				}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				native.PrimaryButton("").Disabled(func() bool { a.rev.Get(); return a.snap().Connection == "Connecting" }).Style(s.Margin(8, 0, 0, 0), s.Gap(6)).OnClick(func() {
					if a.snap().Connection == "Sign in" {
						a.signIn()
					} else if a.snap().Connection != "Connecting" {
						a.show("deploy")
					}
				}).Children(func() {
					native.Show(func() bool { a.rev.Get(); return a.snap().Connection == "Connecting" }, func() {
						native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
					})
					native.Text(func() string {
						a.rev.Get()
						if a.snap().Connection == "Sign in" || a.snap().Connection == "Connecting" {
							return a.t("Sign in with Cloudflare")
						}
						return a.t("Deploy Instance")
					})
				})
			})
		}, func() {
			native.Row().Style(s.Height(40), s.Padding(0, 16), s.Align(s.Center), s.Gap(6), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				toolBtn := []s.Attr{s.Width(28), s.Height(26), s.Padding(0)}
				native.Button("").Label(a.t("Parent folder")).Tooltip(a.t("Parent folder")).Disabled(func() bool {
					a.rev.Get()
					p := a.snap().Path
					return p == "/" || p == ""
				}).Style(toolBtn...).OnClick(func() {
					a.navigate(path.Dir(a.snap().Path))
				}).Children(func() {
					native.Icon(iconArrowLeft).Style(s.Width(14), s.Height(14))
				})
				folderBtn := native.PrimaryButton("").Label(a.t("New folder")).Tooltip(a.t("New folder")).Style(toolBtn...).OnClick(func() { a.folderOpen.Set(!a.folderOpen.Peek()) }).Children(func() {
					native.Icon(iconFolderPlus).Style(s.Width(14), s.Height(14))
				})
				a.inputPopover(folderBtn, a.folderOpen, "folder", "", native.Placement{Side: native.SideBottom, Align: s.Start}, func(name string) error {
					d := a.snap()
					return a.client.NewFolder(d.SelectedInstance, d.Path, name)
				})
				uploadOpen := native.NewSignal(false)
				uploadBtn := native.PrimaryButton("").Label(a.t("Upload")).Tooltip(a.t("Upload")).Style(toolBtn...).OnClick(func() { uploadOpen.Set(!uploadOpen.Peek()) }).Children(func() {
					native.Icon(iconUpload).Style(s.Width(14), s.Height(14))
				})
				native.Popover(uploadBtn, uploadOpen, func(panel native.Element) {
					panel.Style(s.Width(164), s.Padding(4), s.Gap(2), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(-4))
					itemStyle := []s.Attr{s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Gap(8), s.Justify(s.Start), s.FontSize(12), s.BorderWidth(0), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover))}
					native.Button("").Label(a.t("Multiple files")).Style(itemStyle...).OnClick(func() {
						uploadOpen.Set(false)
						a.upload()
					}).Children(func() {
						native.Icon(iconFiles).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
						native.Text(a.t("Multiple files"))
					})
					native.Button("").Label(a.t("Folders")).Style(itemStyle...).OnClick(func() {
						uploadOpen.Set(false)
						a.uploadFolders()
					}).Children(func() {
						native.Icon(iconFolder).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
						native.Text(a.t("Folders"))
					})
				}, native.Placement{Side: native.SideBottom, Align: s.Start})
				native.Show(func() bool { a.rev.Get(); return len(a.snap().SelectedFiles) > 0 }, func() {
					native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Box().Style(s.Width(6))
						icon(iconDownload, a.t("Download selected"), func() {
							sel := a.snap().SelectedFiles
							files := make([]backend.File, 0, len(sel))
							allFiles := a.snap().Files
							for _, id := range sel {
								if i := slices.IndexFunc(allFiles, func(f backend.File) bool { return f.ID == id }); i >= 0 {
									files = append(files, allFiles[i])
								}
							}
							a.download(files...)
						})
						icon(iconCopy, a.t("Copy selected"), func() { a.show("copy") })
						icon(iconMove, a.t("Move selected"), func() { a.show("move") })
						icon(iconLink, a.t("Share selected"), func() { a.show("share") })
						native.Show(func() bool { a.rev.Get(); return a.busy["delete"] }, func() {
							native.Box().Style(s.Width(27), s.Height(26), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								native.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
							})
						}, func() {
							icon(iconTrash, a.t("Delete selected"), func() {
								sel := a.snap().SelectedFiles
								a.run("delete", func() error {
									if err := a.client.Delete(a.snap().SelectedInstance, sel); err != nil {
										return err
									}
									mygo.RunOnMain(func() { a.update(func(d *uiData) { d.SelectedFiles = nil }) })
									return nil
								}, false)
							}).Style(s.TextColor(s.Palette.Danger))
						})
					})
				})
				native.Box().Style(s.Grow(1))
				native.Button("").Label(a.t("Active shares")).Tooltip(a.t("Active shares")).Style(toolBtn...).OnClick(func() { a.show("shares") }).Children(func() {
					native.Icon(iconLink).Style(s.Width(14), s.Height(14))
				})
				native.Button("").Label(a.t("Sort files")).Tooltip(a.t("Sort files")).Style(toolBtn...).PopoverMenuButton(func(m *native.Menu) {
					for _, option := range []sortMode{sortByName, sortBySize, sortByModified} {
						choice := option
						m.Item(a.t(strings.ToUpper(string(choice[:1])) + string(choice[1:]))).Checked(a.snap().Sort == choice).OnClick(func() {
							a.update(func(d *uiData) { d.Sort = choice })
							a.refresh()
						})
					}
				}, native.PopoverMenuButtonOptions{Placement: native.Placement{Side: native.SideBottom, Align: s.End}}).Children(func() {
					native.Icon(iconSort).Style(s.Width(14), s.Height(14))
				})
				native.Button("").Label(a.t("Refresh files")).Tooltip(a.t("Refresh files")).Style(toolBtn...).OnClick(a.loadSelected).Children(func() {
					native.Show(a.refreshing.Get, func() {
						native.Box().Style(s.Width(14), s.Height(14)).Draw(func(painter *native.Painter, r native.Rect) {
							deg := float32(painter.Now().UnixNano()%800_000_000) * 360 / 8e8
							painter.AnimationFrame()
							center := r.Center()
							painter.Transform(native.Rotation(deg).Around(center.X, center.Y), func() {
								painter.Icon(iconRefresh, r, painter.Theme().Text)
							})
						})
					}, func() {
						native.Icon(iconRefresh).Style(s.Width(14), s.Height(14))
					})
				})
			})
			native.Row().Style(s.Height(30), s.Padding(0, 16), s.Align(s.Center), s.Gap(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				native.Box().Style(s.Width(24))
				native.Text(a.t("NAME")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(liveColors.subtle))
				native.Text(a.t("SIZE")).Style(s.Width(90), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(liveColors.subtle))
				native.Text(a.t("MODIFIED")).Style(s.Width(116), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(liveColors.subtle))
				native.Box().Style(s.Width(144))
			})
			native.Show(func() bool { a.rev.Get(); return len(a.snap().CurrentFiles()) == 0 }, func() {
				a.emptyFiles(liveColors)
			}, func() {
				native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					native.Column().Style(s.Padding(8, 12), s.Gap(2)).Children(func() {
						native.ForStore(func() []backend.File { a.rev.Get(); return a.snap().CurrentFiles() }, func(f backend.File) string { return f.ID }, a.fileRow)
					})
				})
			})
		})
	})
}
func (a *App) fileRow(f *native.Store[backend.File]) {
	hovered := native.NewSignal(false)
	native.Row().OnHover(hovered.Set).Style(s.Height(34), s.Padding(0, 4), s.Align(s.Center), s.Gap(4), s.Radius(6), s.Dynamic(func() s.Attr {
		a.rev.Get()
		d := a.snap()
		p := colors(d.Theme)
		bg := s.Transparent
		if slices.Contains(d.SelectedFiles, f.Get().ID) {
			bg = p.chosen
		}
		return s.Of(s.Background(bg), s.Hover(s.Background(p.hover)))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 100 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ButtonBase().Label(a.t("Select %s", path.Base(f.Peek().Path))).Tooltip(a.t("Select")).Style(s.Width(24), s.Height(24), s.Padding(0), s.TextColor(s.Palette.TextMuted)).OnClick(func() { a.selectFile(f.Peek().ID, true); a.refresh() }).Children(func() {
			native.Icon(func() *native.SVG {
				a.rev.Get()
				if slices.Contains(a.snap().SelectedFiles, f.Get().ID) {
					return iconChecked
				}
				return iconSquare
			}).Style(s.Width(16), s.Height(16))
		})
		native.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.Align(s.Center), s.Gap(8)).OnPointer(func(ev native.PointerEvent) {
			if ev.Kind != native.PointerRelease || ev.Button != 0 {
				return
			}
			item := f.Peek()
			if ev.Clicks >= 2 {
				if item.Dir {
					a.navigate(item.Path)
				} else {
					a.download(item)
				}
				return
			}
			a.selectFile(item.ID, ev.Mods&native.Cmd != 0 || ev.Mods&native.Ctrl != 0)
			a.refresh()
		}).Children(func() {
			glyph, color := iconFile, s.Palette.TextMuted
			if f.Peek().Dir {
				glyph, color = iconFolder, s.Palette.Accent
			}
			native.Icon(glyph).Style(s.Width(16), s.Height(16), s.TextColor(color))
			native.Text(func() string { return path.Base(f.Get().Path) }).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.MinWidth(0))
			native.DynamicOn(a.rev.Get, func(_ int) {
				if inst, ok := a.snap().Instance(); ok {
					for _, m := range inst.Mounts {
						if m.Path == f.Peek().Path {
							native.Text(m.Kind).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Padding(2, 5), s.Radius(8), s.Background(liveColors.wash))
						}
					}
				}
			})
		})
		native.Text(func() string {
			v := f.Get()
			if v.Dir {
				return "—"
			}
			return humanize.IBytes(uint64(max(0, v.Size)))
		}).Style(s.Width(90), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		native.Text(func() string { return f.Get().Modified.Format(a.t("Jan 2, 2006")) }).Style(s.Width(116), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		renameOpen := native.NewSignal(false)
		native.Row().Style(s.Width(144), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			native.Show(func() bool {
				a.rev.Get()
				id := f.Peek().ID
				return hovered.Get() || renameOpen.Get() || a.busy["delete:"+id] || a.done["copy:"+id]
			}, func() {
				native.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
					icon(iconDownload, a.t("Download"), func() { a.download(f.Peek()) }).Style(s.Width(22), s.Height(22))
					icon(iconLink, a.t("Share"), func() { a.target = f.Peek().ID; a.show("shareone") }).Style(s.Width(22), s.Height(22))
					renameBtn := icon(iconPencil, a.t("Rename"), func() { renameOpen.Set(!renameOpen.Peek()) }).Style(s.Width(22), s.Height(22))
					a.inputPopover(renameBtn, renameOpen, "rename:"+f.Peek().ID, path.Base(f.Peek().Path), native.Placement{Side: native.SideBottom, Align: s.End}, func(name string) error {
						return a.client.Rename(f.Peek().ID, name)
					})
					icon(iconCopy, a.t("Copy"), func() { a.target = f.Peek().ID; a.show("copyone") }).Style(s.Width(22), s.Height(22))
					icon(iconMove, a.t("Move"), func() { a.target = f.Peek().ID; a.show("moveone") }).Style(s.Width(22), s.Height(22))
					native.DynamicOn(a.rev.Get, func(_ int) {
						id := f.Peek().ID
						if a.busy["delete:"+id] {
							native.Box().Style(s.Width(22), s.Height(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Danger))
							})
							return
						}
						icon(iconTrash, a.t("Delete"), func() {
							a.run("delete:"+id, func() error {
								if err := a.client.Delete(a.snap().SelectedInstance, []string{id}); err != nil {
									return err
								}
								mygo.RunOnMain(func() { a.update(func(d *uiData) { d.SelectedFiles = nil }) })
								return nil
							}, false)
						}).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Danger))
					})
				})
			})
		})
	})
}

func (a *App) emptyFiles(p palette) {
	native.Show(func() bool { a.rev.Get(); inst, ok := a.snap().Instance(); return !ok || len(inst.Mounts) == 0 }, func() {
		native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			native.Icon(iconDatabase).Style(s.Width(28), s.Height(28), s.TextColor(p.subtle))
			native.Text(a.t("No storage mounted")).Style(s.FontSize(14), s.TextColor(p.text))
			native.Text(a.t("Mount an R2 or S3 bucket to start storing files.")).Style(s.FontSize(12), s.TextColor(p.subtle))
			native.PrimaryButton(a.t("Add Mount")).Style(s.Margin(8, 0, 0, 0)).OnClick(func() { a.show("mounts") })
		})
	}, func() {
		native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			native.Icon(iconFolder).Style(s.Width(28), s.Height(28), s.TextColor(p.subtle))
			native.Text(a.t("This folder is empty")).Style(s.FontSize(14), s.TextColor(p.text))
			native.Text(a.t("Add a folder or upload a file to get started.")).Style(s.FontSize(12), s.TextColor(p.subtle))
			native.Row().Style(s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
				native.Button(a.t("New Folder")).OnClick(func() { a.folderOpen.Set(true) })
				native.PrimaryButton(a.t("Upload")).OnClick(a.upload)
			})
		})
	})
}
func (a *App) inputPopover(anchor native.Element, open *native.Signal[bool], key, initial string, place native.Placement, submit func(string) error) {
	native.Popover(anchor, open, func(panel native.Element) {
		val := native.NewSignal(initial)
		errMsg := native.NewSignal("")
		runSubmit := func() {
			v := strings.TrimSpace(val.Peek())
			if v == "" || a.busy[key] {
				return
			}
			errMsg.Set("")
			a.busy[key] = true
			a.refresh()
			go func() {
				err := submit(v)
				mygo.RunOnMain(func() {
					delete(a.busy, key)
					if err != nil {
						errMsg.Set(err.Error())
						a.refresh()
						return
					}
					a.flashDone(key)
					time.AfterFunc(450*time.Millisecond, func() {
						mygo.RunOnMain(func() { open.Set(false) })
					})
				})
			}()
		}
		panel.Style(s.Width(240), s.Padding(8), s.Gap(6), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(-4))
		native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			native.TextInput(val).AutoFocus().Style(s.Grow(1), s.Height(28), s.FontSize(12)).OnKey(func(ev native.KeyEvent) bool {
				if ev.Key == native.KeyEnter {
					runSubmit()
					return true
				}
				return false
			})
			native.PrimaryButton("").Label(a.t("Confirm")).Tooltip(a.t("Confirm")).Disabled(func() bool { a.rev.Get(); return a.busy[key] }).Style(s.Width(28), s.Height(28), s.Padding(0), s.Dynamic(func() s.Attr {
				a.rev.Get()
				if a.done[key] {
					return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
				}
				return s.Of()
			}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).OnClick(runSubmit).Children(func() {
				native.Show(func() bool { a.rev.Get(); return a.busy[key] }, func() {
					native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
				}, func() {
					native.Icon(iconCheck).Style(s.Width(14), s.Height(14))
				})
			})
		})
		native.Show(func() bool { return errMsg.Get() != "" }, func() {
			native.Row().Style(s.Padding(6, 8), s.Radius(5), s.Gap(6), s.Align(s.Center), s.Background(s.Palette.Danger.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.3))).Children(func() {
				native.Icon(iconAlert).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.Danger))
				native.Text(errMsg.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(s.Palette.Danger))
			})
		})
	}, place)
}
func (a *App) enqueueTransfer(name, direction, group string, run func(id string, progress func()) error, onDone func()) {
	id := a.client.AddTransfer(name, direction, group)
	a.client.SetTransfer(id, "queued", 0, 0)
	mygo.RunOnMain(func() { a.pop.Set(true); a.refresh() })
	go func() {
		last := time.Time{}
		err := run(id, func() {
			if time.Since(last) > 100*time.Millisecond {
				last = time.Now()
				mygo.RunOnMain(a.refresh)
			}
		})
		mygo.RunOnMain(func() {
			status := a.client.TransferStatus(id)
			if err != nil && status == "error" {
				a.handleRemoteError(err)
			} else if status == "complete" && onDone != nil {
				onDone()
			}
			a.refresh()
		})
	}()
}

func (a *App) upload() {
	d := a.snap()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Upload files"), Multiple: true})
		if err != nil {
			mygo.RunOnMain(func() { a.handleRemoteError(err) })
			return
		}
		for _, local := range paths {
			name := filepath.Base(local)
			remote := path.Join(d.Path, name)
			a.enqueueTransfer(name, "upload", "", func(id string, progress func()) error {
				return a.client.UploadFile(id, d.SelectedInstance, remote, local, progress)
			}, func() {
				if cur := a.snap(); cur.SelectedInstance == d.SelectedInstance && cur.Path == d.Path {
					a.loadSelected()
				}
			})
		}
	}()
}

func (a *App) uploadFolders() {
	d := a.snap()
	go func() {
		roots, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Upload folders"), Directory: true, Multiple: true})
		if err != nil {
			mygo.RunOnMain(func() { a.handleRemoteError(err) })
			return
		}
		type item struct{ local, remote, name, group string }
		var files []item
		for idx, root := range roots {
			base := filepath.Base(root)
			group := fmt.Sprintf("ul-%d-%d", time.Now().UnixNano(), idx)
			err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				rel, err := filepath.Rel(root, p)
				if err != nil {
					return err
				}
				name := base
				if rel != "." {
					name = path.Join(base, filepath.ToSlash(rel))
				}
				remote := path.Join(d.Path, name)
				if entry.IsDir() {
					if err := a.client.NewFolder(d.SelectedInstance, path.Dir(remote), path.Base(remote)); err != nil {
						var apiErr *backend.APIError
						if !errors.As(err, &apiErr) || !strings.EqualFold(apiErr.Code, "EEXIST") {
							return err
						}
					}
					return nil
				}
				files = append(files, item{local: p, remote: remote, name: name, group: group})
				return nil
			})
			if err != nil {
				mygo.RunOnMain(func() { a.handleRemoteError(err) })
				return
			}
		}
		mygo.RunOnMain(a.loadSelected)
		for _, f := range files {
			a.enqueueTransfer(f.name, "upload", f.group, func(id string, progress func()) error {
				return a.client.UploadFile(id, d.SelectedInstance, f.remote, f.local, progress)
			}, func() {
				if cur := a.snap(); cur.SelectedInstance == d.SelectedInstance && cur.Path == path.Dir(f.remote) {
					a.loadSelected()
				}
			})
		}
	}()
}

func (a *App) download(files ...backend.File) {
	queueFile := func(file backend.File, local, name, group string) {
		a.enqueueTransfer(name, "download", group, func(id string, progress func()) error {
			return a.client.DownloadFile(id, file.InstanceID, file.Path, local, file.Size, progress)
		}, nil)
	}
	hasDir := slices.ContainsFunc(files, func(f backend.File) bool { return f.Dir })
	go func() {
		if !hasDir {
			for _, file := range files {
				local, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("Save file"), DefaultPath: path.Base(file.Path)})
				if err != nil {
					mygo.RunOnMain(func() { a.handleRemoteError(err) })
					return
				}
				if local != "" {
					queueFile(file, local, path.Base(file.Path), "")
				}
			}
			return
		}
		roots, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Save to folder"), Directory: true})
		if err != nil {
			mygo.RunOnMain(func() { a.handleRemoteError(err) })
			return
		}
		if len(roots) == 0 || roots[0] == "" {
			return
		}
		destRoot := roots[0]
		for idx, file := range files {
			base := path.Base(file.Path)
			if !file.Dir {
				queueFile(file, filepath.Join(destRoot, base), base, "")
				continue
			}
			group := fmt.Sprintf("dl-%d-%d", time.Now().UnixNano(), idx)
			localRoot := filepath.Join(destRoot, base)
			if err := os.MkdirAll(localRoot, 0o755); err != nil {
				mygo.RunOnMain(func() { a.handleRemoteError(err) })
				return
			}
			var walk func(remoteDir, relPrefix string) error
			walk = func(remoteDir, relPrefix string) error {
				entries, err := a.client.ListDir(file.InstanceID, remoteDir)
				if err != nil {
					return err
				}
				for _, entry := range entries {
					rel := path.Join(relPrefix, path.Base(entry.Path))
					local := filepath.Join(localRoot, filepath.FromSlash(rel))
					if entry.Dir {
						if err := os.MkdirAll(local, 0o755); err != nil {
							return err
						}
						if err := walk(entry.Path, rel); err != nil {
							return err
						}
						continue
					}
					queueFile(entry, local, path.Join(base, rel), group)
				}
				return nil
			}
			if err := walk(file.Path, ""); err != nil {
				mygo.RunOnMain(func() { a.handleRemoteError(err) })
				return
			}
		}
	}()
}
