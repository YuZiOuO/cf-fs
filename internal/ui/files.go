package ui

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"mime"
	"net/http"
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
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

func (a *App) currentFiles() []backend.File {
	entries := a.entries.Get()
	sortBy := a.sort.Get()
	out := make([]backend.File, 0, len(entries))
	for _, f := range entries {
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
		switch sortBy {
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
	dragOver := native.NewSignal(false)
	selectedItems := func() []backend.File {
		return slices.DeleteFunc(slices.Clone(a.entries.Peek()), func(e backend.File) bool { return !a.selectedFiles.PeekHas(e.Path) })
	}
	native.Column().ContextMenu(func(m *native.Menu) {
		if a.selectedInstance.Peek() == "" {
			return
		}
		m.Item(a.t("New Folder")).OnClick(func() { folderOpen.Set(true) })
		m.Item(a.t("Multiple files")).OnClick(func() { a.upload() })
		m.Item(a.t("Folders")).OnClick(func() { a.uploadFolders() })
		m.Separator()
		m.Item(a.t("Refresh files")).OnClick(a.loadSelected)
	}).OnFileDragOver(dragOver.Set).OnFileDrop(func(paths []string) {
		dragOver.Set(false)
		if a.selectedInstance.Peek() == "" || len(paths) == 0 {
			return
		}
		var files, dirs []string
		for _, p := range paths {
			if info, err := os.Stat(p); err == nil {
				if info.IsDir() {
					dirs = append(dirs, p)
				} else {
					files = append(files, p)
				}
			}
		}
		if len(files) > 0 {
			a.upload(files...)
		}
		if len(dirs) > 0 {
			a.uploadFolders(dirs...)
		}
	}).Style(s.Position(s.Relative), s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(liveColors.base), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 180 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.Show(func() bool { return len(a.instances.Get()) == 0 }, func() {
			native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				native.Icon(iconDatabase).Style(s.Width(28), s.Height(28), s.TextColor(liveColors.subtle))
				native.Text(func() string {
					switch a.connection.Get() {
					case "Sign in":
						return a.t("Sign in to Cloudflare")
					case "Connecting":
						return a.t("Connecting...")
					default:
						return a.t("No instances yet")
					}
				}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				native.PrimaryButton("").Disabled(func() bool { return a.connection.Get() == "Connecting" }).Style(s.Margin(8, 0, 0, 0), s.Gap(6)).OnClick(func() {
					if a.connection.Peek() == "Sign in" {
						a.signIn()
					} else if a.connection.Peek() != "Connecting" {
						a.show("deploy")
					}
				}).Children(func() {
					native.Show(func() bool { return a.connection.Get() == "Connecting" }, func() {
						native.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.AccentText))
					})
					native.Text(func() string {
						if c := a.connection.Get(); c == "Sign in" || c == "Connecting" {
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
					p := a.path.Get()
					return p == "/" || p == ""
				}).Style(toolBtn...).OnClick(func() {
					a.path.Set(path.Clean("/" + path.Dir(a.path.Peek())))
					a.entries.Set(nil)
					a.selectedFiles.Clear()
					a.loadSelected()
				}).Children(func() {
					native.Icon(iconArrowLeft).Style(s.Width(14), s.Height(14))
				})
				a.inputPopover(native.Button("").Label(a.t("New folder")).Tooltip(a.t("New folder")).Style(toolBtn...).OnClick(func() { folderOpen.Set(!folderOpen.Peek()) }).Children(func() {
					native.Icon(iconFolderPlus).Style(s.Width(14), s.Height(14))
				}), folderOpen, "folder", "", native.Placement{Side: native.SideBottom, Align: s.Start}, func(name string) error {
					return a.client.CreateDir(a.selectedInstance.Peek(), a.path.Peek(), name)
				})
				uploadOpen := native.NewSignal(false)
				native.Popover(native.PrimaryButton("").Label(a.t("Upload")).Tooltip(a.t("Upload")).Style(toolBtn...).OnClick(func() { uploadOpen.Set(!uploadOpen.Peek()) }).Children(func() {
					native.Icon(iconUpload).Style(s.Width(14), s.Height(14))
				}), uploadOpen, func(panel native.Element) {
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
				native.Show(func() bool { return a.selectedFiles.Len() > 0 }, func() {
					native.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						native.Box().Style(s.Width(6))
						icon(iconDownload, a.t("Download selected"), func() { a.download(false, selectedItems()...) })
						icon(iconLink, a.t("Share selected"), func() { a.show("share", selectedItems()...) })
						icon(iconCopy, a.t("Copy selected"), func() { a.show("copy", selectedItems()...) })
						icon(iconMove, a.t("Move selected"), func() { a.show("move", selectedItems()...) })
						deleteOpen := native.NewSignal(false)
						a.deletePopover(icon(iconTrash, a.t("Delete selected"), func() { deleteOpen.Set(!deleteOpen.Peek()) }).Style(s.TextColor(s.Palette.Danger)), deleteOpen, "delete", native.Placement{Side: native.SideBottom, Align: s.Start}, selectedItems)
					})
				})
				native.Box().Style(s.Grow(1))
				native.Button("").Label(a.t("Active shares")).Tooltip(a.t("Active shares")).Style(toolBtn...).OnClick(func() { a.show("shares") }).Children(func() {
					native.Icon(iconLink).Style(s.Width(14), s.Height(14))
				})
				native.Button("").Label(a.t("Sort files")).Tooltip(a.t("Sort files")).Style(toolBtn...).PopoverMenuButton(func(m *native.Menu) {
					for _, option := range []sortMode{sortByName, sortBySize, sortByModified} {
						m.Item(a.t(strings.ToUpper(string(option[:1])) + string(option[1:]))).Checked(a.sort.Peek() == option).OnClick(func() {
							a.sort.Set(option)
						})
					}
				}, native.PopoverMenuButtonOptions{Placement: native.Placement{Side: native.SideBottom, Align: s.End}}).Children(func() {
					native.Icon(iconSort).Style(s.Width(14), s.Height(14))
				})
				native.Button("").Label(a.t("Refresh files")).Tooltip(a.t("Refresh files")).Style(toolBtn...).OnClick(a.loadSelected).Children(func() {
					native.Show(func() bool { return a.loading.Get() > 0 }, func() {
						native.Spinner().Style(s.Width(14), s.Height(14))
					}, func() {
						native.Icon(iconRefresh).Style(s.Width(14), s.Height(14))
					})
				})
			})
			native.Row().Style(s.Height(30), s.Padding(0, 16), s.Align(s.Center), s.Gap(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				allSelected := func() bool {
					n := len(a.currentFiles())
					return n > 0 && a.selectedFiles.Len() == n
				}
				native.ButtonBase().Label(a.t("Select all")).Tooltip(a.t("Select all")).Style(s.Width(24), s.Height(24), s.Padding(0), s.TextColor(s.Palette.TextMuted)).OnClick(func() {
					if allSelected() {
						a.selectedFiles.Clear()
						return
					}
					for _, f := range a.currentFiles() {
						a.selectedFiles.Add(f.Path)
					}
				}).Children(func() {
					native.Icon(func() *native.SVG {
						if allSelected() {
							return iconChecked
						}
						return iconSquare
					}).Style(s.Width(16), s.Height(16), s.Dynamic(func() s.Attr {
						if allSelected() {
							return s.TextColor(s.Palette.Accent)
						}
						return s.TextColor(s.Palette.TextMuted)
					}))
				})
				native.Text(a.t("NAME")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(liveColors.subtle))
				native.Text(a.t("SIZE")).Style(s.Width(90), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(liveColors.subtle))
				native.Text(a.t("MODIFIED")).Style(s.Width(116), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(liveColors.subtle))
				native.Box().Style(s.Width(144))
			})
			native.Show(func() bool { return len(a.currentFiles()) == 0 }, func() {
				p := liveColors
				native.Dynamic(func() {
					if a.loading.Get() > 0 {
						native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							native.Spinner().Label(a.t("Loading...")).Style(s.Width(20), s.Height(20), s.TextColor(p.subtle))
						})
						return
					}
					noMount := true
					if tag := a.selectedInstance.Get(); tag != "" {
						for _, inst := range a.instances.Get() {
							if inst.Tag == tag {
								noMount = len(inst.Mounts) == 0
								break
							}
						}
					}
					if noMount {
						native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
							native.Icon(iconDatabase).Style(s.Width(28), s.Height(28), s.TextColor(p.subtle))
							native.Text(a.t("No storage mounted")).Style(s.FontSize(14), s.TextColor(p.text))
							native.Text(a.t("Mount an R2 or S3 bucket to start storing files.")).Style(s.FontSize(12), s.TextColor(p.subtle))
							native.PrimaryButton(a.t("Add Mount")).Style(s.Margin(8, 0, 0, 0)).OnClick(func() { a.show("mounts") })
						})
						return
					}
					native.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
						native.Icon(iconFolder).Style(s.Width(28), s.Height(28), s.TextColor(p.subtle))
						native.Text(a.t("This folder is empty")).Style(s.FontSize(14), s.TextColor(p.text))
						native.Text(a.t("Add a folder or upload a file to get started.")).Style(s.FontSize(12), s.TextColor(p.subtle))
						native.Row().Style(s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
							native.Button(a.t("New Folder")).OnClick(func() { folderOpen.Set(true) })
							native.PrimaryButton(a.t("Upload")).OnClick(func() { a.upload() })
						})
					})
				})
			}, func() {
				native.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					native.Column().Style(s.Padding(8, 12), s.Gap(2)).Children(func() {
						native.ForStore(a.currentFiles, func(f backend.File) string { return f.Path }, a.fileRow)
					})
				})
			})
		})
		native.Show(func() bool { return dragOver.Get() && a.selectedInstance.Get() != "" }, func() {
			native.Column().Style(s.Position(s.Absolute), s.Top(8), s.Right(8), s.Bottom(8), s.Left(8), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Background(s.Palette.Accent.Alpha(0.08)), s.BorderWidth(2), s.BorderColor(s.Palette.Accent)).Children(func() {
				native.Icon(iconUpload).Style(s.Width(28), s.Height(28), s.TextColor(s.Palette.Accent))
				native.Text(a.t("Drop to upload")).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent))
			})
		})
	})
}

func (a *App) fileRow(f *native.Store[backend.File]) {
	hovered := native.NewSignal(false)
	renameOpen := native.NewSignal(false)
	deleteOpen := native.NewSignal(false)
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
	native.Row().ContextMenu(func(m *native.Menu) {
		targets := rowTargets()
		if len(targets) == 1 && !targets[0].Dir && previewable(targets[0].Path) {
			m.Item(a.t("Preview")).OnClick(func() { a.preview(targets[0]) })
		}
		m.Item(a.t("Download")).OnClick(func() { a.download(false, targets...) })
		m.Item(a.t("Save as...")).OnClick(func() { a.download(true, targets...) })
		m.Item(a.t("Share")).OnClick(func() { a.show("share", targets...) })
		m.Separator()
		if len(targets) == 1 {
			m.Item(a.t("Rename")).OnClick(func() { renameOpen.Set(true) })
		}
		m.Item(a.t("Copy")).OnClick(func() { a.show("copy", targets...) })
		m.Item(a.t("Move")).OnClick(func() { a.show("move", targets...) })
		m.Separator()
		m.Item(a.t("Delete")).Danger().OnClick(func() { deleteOpen.Set(true) })
	}).OnHover(hovered.Set).Style(s.Height(34), s.Padding(0, 4), s.Align(s.Center), s.Gap(4), s.Radius(6), s.Dynamic(func() s.Attr {
		p := liveColors
		bg := s.Transparent
		if a.selectedFiles.Has(f.Get().Path) {
			bg = p.chosen
		}
		return s.Of(s.Background(bg), s.Hover(s.Background(p.hover)))
	}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 100 * time.Millisecond, Ease: native.EaseOut}})).Children(func() {
		native.ButtonBase().Label(a.t("Select %s", path.Base(f.Peek().Path))).Tooltip(a.t("Select")).Style(s.Width(24), s.Height(24), s.Padding(0), s.TextColor(s.Palette.TextMuted)).OnClick(func() { a.selectedFiles.Toggle(f.Peek().Path) }).Children(func() {
			native.Icon(func() *native.SVG {
				if a.selectedFiles.Has(f.Get().Path) {
					return iconChecked
				}
				return iconSquare
			}).Style(s.Width(16), s.Height(16), s.Dynamic(func() s.Attr {
				if a.selectedFiles.Has(f.Get().Path) {
					return s.TextColor(s.Palette.Accent)
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
		})
		native.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.Align(s.Center), s.Gap(8)).OnPointer(func(ev native.PointerEvent) {
			if ev.Kind != native.PointerRelease || ev.Button != 0 {
				return
			}
			item := f.Peek()
			if ev.Clicks >= 2 {
				if item.Dir {
					a.path.Set(path.Clean("/" + item.Path))
					a.entries.Set(nil)
					a.selectedFiles.Clear()
					a.loadSelected()
				} else if previewable(item.Path) {
					a.preview(item)
				} else {
					a.download(false, item)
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
			} else if ct := mime.TypeByExtension(path.Ext(item.Path)); strings.HasPrefix(ct, "image/") {
				glyph = iconImage
			} else if strings.HasPrefix(ct, "video/") {
				glyph = iconVideo
			} else if strings.HasPrefix(ct, "audio/") {
				glyph = iconAudio
			} else if strings.Contains(ct, "epub") {
				glyph, color = iconBook, s.Palette.Warning
			} else if strings.Contains(ct, "zip") || strings.Contains(ct, "tar") || strings.Contains(ct, "compressed") || strings.Contains(ct, "archive") {
				glyph = iconArchive
			} else if strings.Contains(ct, "spreadsheet") || strings.Contains(ct, "excel") || strings.HasPrefix(ct, "text/csv") {
				glyph, color = iconSheet, s.Palette.Success
			} else if strings.Contains(ct, "presentation") || strings.Contains(ct, "powerpoint") {
				glyph, color = iconSlides, s.Palette.Warning
			} else if strings.Contains(ct, "wordprocessingml") || strings.Contains(ct, "msword") {
				glyph, color = iconWord, s.Palette.Accent
			} else if ct == "application/pdf" {
				glyph, color = iconPDF, s.Palette.Danger
			} else if strings.Contains(ct, "json") || strings.Contains(ct, "javascript") || strings.Contains(ct, "xml") || strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "text/css") {
				glyph = iconCode
			}
			native.Icon(glyph).Style(s.Width(16), s.Height(16), s.TextColor(color))
			native.Text(func() string { return path.Base(f.Get().Path) }).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.MinWidth(0))
			if f.Peek().Dir {
				native.Dynamic(func() {
					tag := a.selectedInstance.Get()
					for _, inst := range a.instances.Get() {
						if inst.Tag != tag {
							continue
						}
						for _, m := range inst.Mounts {
							if m.Path == f.Peek().Path {
								c := s.Hex("#0D9488")
								if strings.EqualFold(m.Kind, "R2") {
									c = s.Hex("#F38020")
								}
								native.Text(m.Kind).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(c), s.Padding(2, 5), s.Radius(8), s.Background(c.Alpha(0.12)))
							}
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
				return hovered.Get() || renameOpen.Get() || deleteOpen.Get() || a.busy.Has("delete:"+p) || a.done.Has("copy:"+p)
			}, func() {
				native.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
					native.Dynamic(func() {
						a.transferRev.Get()
						item := f.Peek()
						local := filepath.Join(a.downloadDir.Get(), item.InstanceID, filepath.FromSlash(strings.TrimPrefix(item.Path, "/")))
						if !item.Dir {
							if info, err := os.Stat(local); err == nil && info.Size() == item.Size && !info.ModTime().Before(item.Modified) {
								icon(iconFolder, a.t("Open folder"), func() {
									if err := mygo.Shell.OpenExternal(filepath.Dir(local)); err != nil {
										a.showError(err.Error())
									}
								}).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Success))
								return
							}
						}
						icon(iconDownload, a.t("Download"), func() { a.download(false, item) }).Style(s.Width(22), s.Height(22))
					})
					icon(iconLink, a.t("Share"), func() { a.show("share", f.Peek()) }).Style(s.Width(22), s.Height(22))
					a.inputPopover(icon(iconPencil, a.t("Rename"), func() { renameOpen.Set(!renameOpen.Peek()) }).Style(s.Width(22), s.Height(22)), renameOpen, "rename:"+f.Peek().Path, path.Base(f.Peek().Path), native.Placement{Side: native.SideBottom, Align: s.End}, func(name string) error {
						item := f.Peek()
						return a.client.Rename(item.InstanceID, item.Path, name)
					})
					icon(iconCopy, a.t("Copy"), func() { a.show("copy", f.Peek()) }).Style(s.Width(22), s.Height(22))
					icon(iconMove, a.t("Move"), func() { a.show("move", f.Peek()) }).Style(s.Width(22), s.Height(22))
					a.deletePopover(icon(iconTrash, a.t("Delete"), func() { deleteOpen.Set(!deleteOpen.Peek()) }).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.Danger)), deleteOpen, "delete:"+f.Peek().Path, native.Placement{Side: native.SideBottom, Align: s.End}, rowTargets)
				})
			})
		})
	})
}

func (a *App) deletePopover(anchor native.Element, open *native.Signal[bool], key string, place native.Placement, getTargets func() []backend.File) {
	native.Popover(anchor, open, func(panel native.Element) {
		panel.Style(s.Padding(6), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.12)}), popoverMotion(-4))
		targets := getTargets()
		label := a.t("Delete")
		if len(targets) > 1 {
			label = label + " " + strconv.Itoa(len(targets))
		}
		a.actionButton(true, key, label, func() {
			a.run(key, func() error { return a.client.Delete(a.selectedInstance.Peek(), targets) }, func() {
				open.Set(false)
				a.selectedFiles.Clear()
				next := slices.DeleteFunc(slices.Clone(a.entries.Peek()), func(f backend.File) bool {
					return slices.ContainsFunc(targets, func(t backend.File) bool { return t.Path == f.Path })
				})
				a.dirCache[strconv.FormatInt(a.session, 10)+":"+a.selectedInstance.Peek()+":"+a.path.Peek()] = next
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
			if v == "" || a.busy.PeekHas(key) {
				return
			}
			errMsg.Set("")
			a.busy.Add(key)
			go func() {
				err := submit(v)
				a.winCtx.Post(func() {
					a.busy.Delete(key)
					if err != nil {
						errMsg.Set(err.Error())
						return
					}
					a.flashDone(key)
					a.loadSelected()
					time.AfterFunc(450*time.Millisecond, func() {
						a.winCtx.Post(func() { open.Set(false) })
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
			native.PrimaryButton("").Label(a.t("Confirm")).Tooltip(a.t("Confirm")).Disabled(func() bool { return a.busy.Has(key) }).Style(s.Width(28), s.Height(28), s.Padding(0), s.Dynamic(func() s.Attr {
				if a.done.Has(key) {
					return s.Of(s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.BorderColor(s.Palette.Success))
				}
				return s.Of()
			}), native.Animate(&native.Transition{Colors: true, Animation: native.Animation{Duration: 140 * time.Millisecond, Ease: native.EaseOut}})).OnClick(runSubmit).Children(func() {
				native.Show(func() bool { return a.busy.Has(key) }, func() {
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

func (a *App) preview(item backend.File) {
	inst, ok := a.instance()
	if !ok {
		return
	}
	go func() {
		local := filepath.Join(a.downloadDir.Peek(), inst.Tag, filepath.FromSlash(strings.TrimPrefix(item.Path, "/")))
		var previewURL string
		if info, err := os.Stat(local); err == nil && info.Size() == item.Size && !info.ModTime().Before(item.Modified) {
			previewURL = "file:///" + strings.TrimPrefix(filepath.ToSlash(local), "/")
		} else {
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
					bar := native.Current().TitleBar()
					native.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(liveColors.base)).Children(func() {
						native.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
							b := bar.Get()
							return s.Of(s.Height(max(float32(38), b.Height)), s.Padding(0, max(float32(12), b.Right+8), 0, max(float32(12), b.Left+8)))
						}), s.Align(s.Center), s.Gap(8), s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
							native.Text(path.Base(item.Path)).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
							icon(iconDownload, a.t("Download"), func() { a.download(false, item) }).Style(s.Width(26), s.Height(26))
						})
						native.Show(func() bool { return wvSig.Get() != nil }, func() {
							native.WebView(wvSig.Get()).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
						})
					})
				}),
			})
			if wv, err := win.NewWebView(mygo.WebViewOptions{URL: previewURL}); err == nil {
				wvSig.Set(wv)
			}
		})
	}()
}

func (a *App) upload(paths ...string) {
	instID, curPath := a.selectedInstance.Peek(), a.path.Peek()
	go func() {
		if len(paths) == 0 {
			var err error
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Upload files"), Multiple: true})
			if err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
		}
		if len(paths) > 0 {
			a.winCtx.Post(func() { a.pop.Set(true) })
		}
		for _, local := range paths {
			name := filepath.Base(local)
			remote := path.Join(curPath, name)
			var size int64
			if info, err := os.Stat(local); err == nil {
				size = info.Size()
			}
			a.tx.Enqueue(
				backend.Transfer{Name: name, Direction: "upload"},
				size,
				func(ctx context.Context) (*http.Response, error) {
					return a.client.Upload(ctx, instID, remote, local)
				},
				func() {
					a.winCtx.Post(func() {
						if a.selectedInstance.Peek() == instID && a.path.Peek() == curPath && a.loading.Peek() == 0 {
							a.loadSelected()
						}
					})
				},
				nil,
			)
		}
	}()
}

func (a *App) uploadFolders(roots ...string) {
	instID, curPath := a.selectedInstance.Peek(), a.path.Peek()
	go func() {
		if len(roots) == 0 {
			var err error
			roots, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Upload folders"), Directory: true, Multiple: true})
			if err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
		}
		type item struct {
			local, remote, name, group string
			size                       int64
		}
		var files []item
		dirsByDepth := map[int][]string{}
		maxDepth := 0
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
					d := strings.Count(remote, "/")
					dirsByDepth[d] = append(dirsByDepth[d], remote)
					maxDepth = max(maxDepth, d)
					return nil
				}
				var size int64
				if info, err := entry.Info(); err == nil {
					size = info.Size()
				}
				files = append(files, item{local: p, remote: remote, name: name, group: group, size: size})
				return nil
			})
			if err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
		}
		for d := 0; d <= maxDepth; d++ {
			var g errgroup.Group
			g.SetLimit(6)
			for _, remote := range dirsByDepth[d] {
				g.Go(func() error {
					err := a.client.CreateDir(instID, path.Dir(remote), path.Base(remote))
					if apiErr, ok := errors.AsType[*backend.APIError](err); ok && strings.EqualFold(apiErr.Code, "EEXIST") {
						return nil
					}
					return err
				})
			}
			if err := g.Wait(); err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
		}
		a.winCtx.Post(func() {
			a.loadSelected()
			if len(files) > 0 {
				a.pop.Set(true)
			}
		})
		for _, f := range files {
			a.tx.Enqueue(
				backend.Transfer{Name: f.name, Direction: "upload", Group: f.group},
				f.size,
				func(ctx context.Context) (*http.Response, error) {
					return a.client.Upload(ctx, instID, f.remote, f.local)
				},
				func() {
					a.winCtx.Post(func() {
						if a.selectedInstance.Peek() == instID && a.path.Peek() == path.Dir(f.remote) && a.loading.Peek() == 0 {
							a.loadSelected()
						}
					})
				},
				nil,
			)
		}
	}()
}

func (a *App) download(saveAs bool, files ...backend.File) {
	queueFile := func(file backend.File, local, name, group string) {
		_ = os.MkdirAll(filepath.Dir(local), 0o755)
		a.winCtx.Post(func() { a.pop.Set(true) })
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
		var destRoot string
		if saveAs && hasDir {
			roots, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: a.t("Save to folder"), Directory: true})
			if err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
			if len(roots) == 0 || roots[0] == "" {
				return
			}
			destRoot = roots[0]
		}
		dlDir := a.downloadDir.Peek()
		for _, file := range files {
			base := path.Base(file.Path)
			local := filepath.Join(dlDir, file.InstanceID, filepath.FromSlash(strings.TrimPrefix(file.Path, "/")))
			if saveAs && hasDir {
				local = filepath.Join(destRoot, base)
			} else if saveAs {
				picked, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("Save file"), DefaultPath: base})
				if err != nil {
					a.winCtx.Post(func() { a.handleRemoteError(err) })
					return
				}
				if picked == "" {
					continue
				}
				local = picked
			}
			if !file.Dir {
				queueFile(file, local, base, "")
				continue
			}
			group := uuid.NewString()
			if err := os.MkdirAll(local, 0o755); err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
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
					target := filepath.Join(local, filepath.FromSlash(rel))
					if entry.Dir {
						if err := os.MkdirAll(target, 0o755); err != nil {
							return err
						}
						if err := walk(entry.Path, rel); err != nil {
							return err
						}
						continue
					}
					queueFile(entry, target, path.Join(base, rel), group)
				}
				return nil
			}
			if err := walk(file.Path, ""); err != nil {
				a.winCtx.Post(func() { a.handleRemoteError(err) })
				return
			}
		}
	}()
}
