package ui

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"net/http"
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
	"github.com/google/uuid"
)

func (a *App) currentFiles() []backend.File {
	out := make([]backend.File, 0, len(a.entries))
	for _, f := range a.entries {
		if !strings.HasPrefix(path.Base(f.Path), ".") {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(x, y backend.File) int {
		if x.Dir != y.Dir {
			if x.Dir {
				return -1
			}
			return 1
		}
		switch a.sort {
		case sortBySize:
			if x.Size != y.Size {
				return cmp.Compare(x.Size, y.Size)
			}
		case sortByModified:
			if !x.Modified.Equal(y.Modified) {
				return y.Modified.Compare(x.Modified)
			}
		}
		return cmp.Compare(strings.ToLower(x.Path), strings.ToLower(y.Path))
	})
	return out
}

func (a *App) files() {
	folderOpen := native.NewSignal(false)
	selectedItems := func() []backend.File {
		out := make([]backend.File, 0, len(a.selectedFiles))
		for _, p := range a.selectedFiles {
			if i := slices.IndexFunc(a.entries, func(f backend.File) bool { return f.Path == p }); i >= 0 {
				out = append(out, a.entries[i])
			}
		}
		return out
	}
	native.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Dynamic(func() s.Attr { a.rev.Get(); return s.Background(colors(a.theme).base) }), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.Show(func() bool { a.rev.Get(); return len(a.instances) == 0 }, func() {
			native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				native.Icon(iconDatabase).Style(s.Width(28), s.Height(28), s.TextColor(liveColors.subtle))
				native.Text(func() string {
					a.rev.Get()
					if a.connection == "Sign in" {
						return a.t("Sign in to Cloudflare")
					}
					if a.connection == "Connecting" {
						return a.t("Connecting...")
					}
					return a.t("No instances yet")
				}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				native.PrimaryButton("").Disabled(func() bool { a.rev.Get(); return a.connection == "Connecting" }).Style(s.Margin(8, 0, 0, 0), s.Gap(6)).OnClick(func() {
					if a.connection == "Sign in" {
						a.signIn()
					} else if a.connection != "Connecting" {
						a.show("deploy")
					}
				}).Children(func() {
					native.Show(func() bool { a.rev.Get(); return a.connection == "Connecting" }, func() {
						native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
					})
					native.Text(func() string {
						a.rev.Get()
						if a.connection == "Sign in" || a.connection == "Connecting" {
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
					return a.path == "/" || a.path == ""
				}).Style(toolBtn...).OnClick(func() {
					a.path, a.entries, a.selectedFiles = path.Clean("/"+path.Dir(a.path)), nil, nil
					a.refresh()
					a.loadSelected()
				}).Children(func() {
					native.Icon(iconArrowLeft).Style(s.Width(14), s.Height(14))
				})
				folderBtn := native.PrimaryButton("").Label(a.t("New folder")).Tooltip(a.t("New folder")).Style(toolBtn...).OnClick(func() { folderOpen.Set(!folderOpen.Peek()) }).Children(func() {
					native.Icon(iconFolderPlus).Style(s.Width(14), s.Height(14))
				})
				a.inputPopover(folderBtn, folderOpen, "folder", "", native.Placement{Side: native.SideBottom, Align: s.Start}, func(name string) error {
					return a.client.CreateDir(a.selectedInstance, a.path, name)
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
				native.Show(func() bool { a.rev.Get(); return len(a.selectedFiles) > 0 }, func() {
					native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Box().Style(s.Width(6))
						icon(iconDownload, a.t("Download selected"), func() { a.download(selectedItems()...) })
						icon(iconCopy, a.t("Copy selected"), func() { a.show("copy", selectedItems()...) })
						icon(iconMove, a.t("Move selected"), func() { a.show("move", selectedItems()...) })
						icon(iconLink, a.t("Share selected"), func() { a.show("share", selectedItems()...) })
						native.Show(func() bool { a.rev.Get(); return a.actions["delete"] == "busy" }, func() {
							native.Box().Style(s.Width(27), s.Height(26), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								native.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
							})
						}, func() {
							icon(iconTrash, a.t("Delete selected"), func() {
								instID, targets := a.selectedInstance, selectedItems()
								a.run("delete", func() error {
									return a.client.Delete(instID, targets)
								}, func() {
									a.selectedFiles = nil
									a.loadSelected()
								})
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
						m.Item(a.t(strings.ToUpper(string(choice[:1])) + string(choice[1:]))).Checked(a.sort == choice).OnClick(func() {
							a.sort = choice
							a.refresh()
						})
					}
				}, native.PopoverMenuButtonOptions{Placement: native.Placement{Side: native.SideBottom, Align: s.End}}).Children(func() {
					native.Icon(iconSort).Style(s.Width(14), s.Height(14))
				})
				native.Button("").Label(a.t("Refresh files")).Tooltip(a.t("Refresh files")).Style(toolBtn...).OnClick(a.loadSelected).Children(func() {
					native.Show(func() bool { return a.loading.Get() > 0 }, func() {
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
			native.Show(func() bool { a.rev.Get(); return len(a.currentFiles()) == 0 }, func() {
				p := liveColors
				native.Show(func() bool { a.rev.Get(); inst, ok := a.instance(); return !ok || len(inst.Mounts) == 0 }, func() {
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
							native.Button(a.t("New Folder")).OnClick(func() { folderOpen.Set(true) })
							native.PrimaryButton(a.t("Upload")).OnClick(a.upload)
						})
					})
				})
			}, func() {
				native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					native.Column().Style(s.Padding(8, 12), s.Gap(2)).Children(func() {
						native.ForStore(func() []backend.File { a.rev.Get(); return a.currentFiles() }, func(f backend.File) string { return f.Path }, a.fileRow)
					})
				})
			})
		})
	})
}

func (a *App) fileRow(f *native.Store[backend.File]) {
	hovered := native.NewSignal(false)
	toggleSelect := func(id string, additive bool) {
		if !additive {
			a.selectedFiles = []string{id}
		} else if i := slices.Index(a.selectedFiles, id); i >= 0 {
			a.selectedFiles = slices.Delete(a.selectedFiles, i, i+1)
		} else {
			a.selectedFiles = append(a.selectedFiles, id)
		}
		a.refresh()
	}
	native.Row().OnHover(hovered.Set).Style(s.Height(34), s.Padding(0, 4), s.Align(s.Center), s.Gap(4), s.Radius(6), s.Dynamic(func() s.Attr {
		a.rev.Get()
		p := colors(a.theme)
		bg := s.Transparent
		if slices.Contains(a.selectedFiles, f.Get().Path) {
			bg = p.chosen
		}
		return s.Of(s.Background(bg), s.Hover(s.Background(p.hover)))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 100 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ButtonBase().Label(a.t("Select %s", path.Base(f.Peek().Path))).Tooltip(a.t("Select")).Style(s.Width(24), s.Height(24), s.Padding(0), s.TextColor(s.Palette.TextMuted)).OnClick(func() { toggleSelect(f.Peek().Path, true) }).Children(func() {
			native.Icon(func() *native.SVG {
				a.rev.Get()
				if slices.Contains(a.selectedFiles, f.Get().Path) {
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
					a.path, a.entries, a.selectedFiles = path.Clean("/"+item.Path), nil, nil
					a.refresh()
					a.loadSelected()
				} else {
					a.download(item)
				}
				return
			}
			toggleSelect(item.Path, ev.Mods&native.Cmd != 0 || ev.Mods&native.Ctrl != 0)
		}).Children(func() {
			glyph, color := iconFile, s.Palette.TextMuted
			if f.Peek().Dir {
				glyph, color = iconFolder, s.Palette.Accent
			}
			native.Icon(glyph).Style(s.Width(16), s.Height(16), s.TextColor(color))
			native.Text(func() string { return path.Base(f.Get().Path) }).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.MinWidth(0))
			native.DynamicOn(a.rev.Get, func(_ int) {
				if inst, ok := a.instance(); ok {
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
				p := f.Peek().Path
				return hovered.Get() || renameOpen.Get() || a.actions["delete:"+p] == "busy" || a.actions["copy:"+p] == "done"
			}, func() {
				native.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
					icon(iconDownload, a.t("Download"), func() { a.download(f.Peek()) }).Style(s.Width(22), s.Height(22))
					icon(iconLink, a.t("Share"), func() { a.show("share", f.Peek()) }).Style(s.Width(22), s.Height(22))
					renameBtn := icon(iconPencil, a.t("Rename"), func() { renameOpen.Set(!renameOpen.Peek()) }).Style(s.Width(22), s.Height(22))
					a.inputPopover(renameBtn, renameOpen, "rename:"+f.Peek().Path, path.Base(f.Peek().Path), native.Placement{Side: native.SideBottom, Align: s.End}, func(name string) error {
						item := f.Peek()
						return a.client.Rename(item.InstanceID, item.Path, name)
					})
					icon(iconCopy, a.t("Copy"), func() { a.show("copy", f.Peek()) }).Style(s.Width(22), s.Height(22))
					icon(iconMove, a.t("Move"), func() { a.show("move", f.Peek()) }).Style(s.Width(22), s.Height(22))
					native.DynamicOn(a.rev.Get, func(_ int) {
						item := f.Peek()
						if a.actions["delete:"+item.Path] == "busy" {
							native.Box().Style(s.Width(22), s.Height(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Danger))
							})
							return
						}
						icon(iconTrash, a.t("Delete"), func() {
							instID := a.selectedInstance
							a.run("delete:"+item.Path, func() error {
								return a.client.Delete(instID, []backend.File{item})
							}, func() {
								a.selectedFiles = nil
								a.loadSelected()
							})
						}).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Danger))
					})
				})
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
			if v == "" || a.actions[key] == "busy" {
				return
			}
			errMsg.Set("")
			a.actions[key] = "busy"
			a.refresh()
			go func() {
				err := submit(v)
				mygo.RunOnMain(func() {
					delete(a.actions, key)
					if err != nil {
						errMsg.Set(err.Error())
						a.refresh()
						return
					}
					a.flashDone(key)
					a.loadSelected()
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
			native.PrimaryButton("").Label(a.t("Confirm")).Tooltip(a.t("Confirm")).Disabled(func() bool { a.rev.Get(); return a.actions[key] == "busy" }).Style(s.Width(28), s.Height(28), s.Padding(0), s.Dynamic(func() s.Attr {
				a.rev.Get()
				if a.actions[key] == "done" {
					return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
				}
				return s.Of()
			}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).OnClick(runSubmit).Children(func() {
				native.Show(func() bool { a.rev.Get(); return a.actions[key] == "busy" }, func() {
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

func (a *App) upload() {
	instID, curPath := a.selectedInstance, a.path
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Upload files"), Multiple: true})
		if err != nil {
			mygo.RunOnMain(func() { a.handleRemoteError(err) })
			return
		}
		if len(paths) > 0 {
			mygo.RunOnMain(func() { a.pop.Set(true) })
		}
		for _, local := range paths {
			name := filepath.Base(local)
			remote := path.Join(curPath, name)
			a.tx.Enqueue(
				backend.Transfer{Name: name, Direction: "upload"},
				0,
				func(ctx context.Context) (*http.Response, error) {
					return a.client.Upload(ctx, instID, remote, local)
				},
				func() {
					mygo.RunOnMain(func() {
						if a.selectedInstance == instID && a.path == curPath {
							a.loadSelected()
						}
					})
				},
				nil,
			)
		}
	}()
}

func (a *App) uploadFolders() {
	instID, curPath := a.selectedInstance, a.path
	go func() {
		roots, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Upload folders"), Directory: true, Multiple: true})
		if err != nil {
			mygo.RunOnMain(func() { a.handleRemoteError(err) })
			return
		}
		type item struct{ local, remote, name, group string }
		var files []item
		for _, root := range roots {
			base := filepath.Base(root)
			group := uuid.NewString()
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
				remote := path.Join(curPath, name)
				if entry.IsDir() {
					if err := a.client.CreateDir(instID, path.Dir(remote), path.Base(remote)); err != nil {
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
		mygo.RunOnMain(func() {
			a.loadSelected()
			if len(files) > 0 {
				a.pop.Set(true)
			}
		})
		for _, f := range files {
			remote, local := f.remote, f.local
			a.tx.Enqueue(
				backend.Transfer{Name: f.name, Direction: "upload", Group: f.group},
				0,
				func(ctx context.Context) (*http.Response, error) {
					return a.client.Upload(ctx, instID, remote, local)
				},
				func() {
					mygo.RunOnMain(func() {
						if a.selectedInstance == instID && a.path == path.Dir(remote) {
							a.loadSelected()
						}
					})
				},
				nil,
			)
		}
	}()
}

func (a *App) download(files ...backend.File) {
	queueFile := func(file backend.File, local, name, group string) {
		mygo.RunOnMain(func() { a.pop.Set(true) })
		a.tx.Enqueue(
			backend.Transfer{Name: name, Direction: "download", Group: group},
			file.Size,
			func(ctx context.Context) (*http.Response, error) {
				return a.client.Download(ctx, file.InstanceID, file.Path, local)
			},
			nil,
			func() { _ = os.Remove(local + ".ipull") },
		)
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
		for _, file := range files {
			base := path.Base(file.Path)
			if !file.Dir {
				queueFile(file, filepath.Join(destRoot, base), base, "")
				continue
			}
			group := uuid.NewString()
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
