package backend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cf-fs-desktop/internal/rpc"

	"github.com/VividCortex/ewma"
	"github.com/dustin/go-humanize"
	"github.com/samber/lo"
	"github.com/tmaxmax/go-sse"
	"golang.org/x/sync/errgroup"
)

type Transfer struct {
	ID, Name, Direction, Status, Speed, Group string
	Progress                                  int // -1 for indeterminate, 0..100 for percentage
}

type DownloadTarget struct {
	File      File
	LocalPath string
}

type Transfers struct {
	client    *Client
	onChange  func()
	onError   func(error)
	mu        sync.RWMutex
	items     []*transferTask
	seq       uint64
	semMu     sync.Mutex
	semCond   *sync.Cond
	active    int
	maxActive int
}

type transferTask struct {
	Transfer
	run       func(context.Context) (*http.Response, error)
	onDone    func()
	onCleanup func()
	totalSize int64
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	lastBytes int64
	lastTime  time.Time
	speed     ewma.MovingAverage
}

func NewTransfers(client *Client, onChange func(), onError func(error)) *Transfers {
	if onChange == nil {
		onChange = func() {}
	}
	q := &Transfers{client: client, onChange: onChange, onError: onError, maxActive: 4}
	q.semCond = sync.NewCond(&q.semMu)
	return q
}

func (q *Transfers) List() []Transfer {
	q.mu.RLock()
	defer q.mu.RUnlock()
	return lo.Map(q.items, func(t *transferTask, _ int) Transfer { return t.Transfer })
}

func (q *Transfers) UploadPaths(instID, remoteDir string, folders bool, roots []string, onDirCreated func(), onFileDone func(parentDir string)) (int, error) {
	queueFile := func(local, name, group string, size int64) {
		remote := path.Join(remoteDir, name)
		parent := remoteDir
		if folders {
			parent = path.Dir(remote)
		}
		var onDone func()
		if onFileDone != nil {
			onDone = func() { onFileDone(parent) }
		}
		q.enqueue(Transfer{Name: name, Direction: "upload", Group: group}, size,
			func(ctx context.Context) (*http.Response, error) {
				return q.client.rpcClient.ShellUpload(ctx, rpc.ShellUploadJSONRequestBody{
					Tag: instID, Path: remote, LocalPath: local,
				})
			}, onDone, nil)
	}
	if !folders {
		for _, local := range roots {
			var size int64
			if info, err := os.Stat(local); err == nil {
				size = info.Size()
			}
			queueFile(local, filepath.Base(local), "", size)
		}
		return len(roots), nil
	}
	type uploadItem struct {
		local, name, group string
		size               int64
	}
	var files []uploadItem
	dirsByDepth := map[int][]string{}
	maxDepth := 0
	for _, root := range roots {
		base := filepath.Base(root)
		group := rand.Text()
		err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			name := path.Join(base, filepath.ToSlash(rel))
			remote := path.Join(remoteDir, name)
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
			files = append(files, uploadItem{local: p, name: name, group: group, size: size})
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	for d := 0; d <= maxDepth; d++ {
		var g errgroup.Group
		g.SetLimit(6)
		for _, remote := range dirsByDepth[d] {
			g.Go(func() error {
				err := q.client.CreateDir(instID, path.Dir(remote), path.Base(remote))
				if apiErr, ok := errors.AsType[*APIError](err); ok && strings.EqualFold(apiErr.Code, "EEXIST") {
					return nil
				}
				return err
			})
		}
		if err := g.Wait(); err != nil {
			return 0, err
		}
	}
	if onDirCreated != nil {
		onDirCreated()
	}
	for _, f := range files {
		queueFile(f.local, f.name, f.group, f.size)
	}
	return len(files), nil
}

func (q *Transfers) DownloadFiles(ctx context.Context, targets []DownloadTarget, onQueued func()) error {
	queueFile := func(file File, local, name, group string) {
		_ = os.MkdirAll(filepath.Dir(local), 0o755)
		if onQueued != nil {
			onQueued()
		}
		q.enqueue(Transfer{Name: name, Direction: "download", Group: group}, file.Size,
			func(c context.Context) (*http.Response, error) {
				return q.client.rpcClient.ShellDownload(c, rpc.ShellDownloadJSONRequestBody{
					Tag: file.InstanceID, Path: file.Path, LocalPath: local,
				})
			}, nil, func() { _ = os.Remove(local + ".ipull") })
	}
	for _, target := range targets {
		file, local := target.File, target.LocalPath
		base := path.Base(file.Path)
		if !file.Dir {
			queueFile(file, local, base, "")
			continue
		}
		group := rand.Text()
		var walk func(string, string) error
		walk = func(remoteDir, relPrefix string) error {
			if err := os.MkdirAll(filepath.Join(local, filepath.FromSlash(relPrefix)), 0o755); err != nil {
				return err
			}
			entries, err := q.client.ListDir(ctx, file.InstanceID, remoteDir)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				rel := path.Join(relPrefix, path.Base(entry.Path))
				if entry.Dir {
					if err := walk(entry.Path, rel); err != nil {
						return err
					}
					continue
				}
				queueFile(entry, filepath.Join(local, filepath.FromSlash(rel)), path.Join(base, rel), group)
			}
			return nil
		}
		if err := walk(file.Path, ""); err != nil {
			return err
		}
	}
	return nil
}

func (q *Transfers) enqueue(item Transfer, totalSize int64, run func(context.Context) (*http.Response, error), onDone, onCleanup func()) string {
	c, cancel := context.WithCancel(context.Background())
	q.mu.Lock()
	q.seq++
	item.ID = fmt.Sprintf("tx-%d", q.seq)
	item.Status = "queued"
	if totalSize <= 0 {
		item.Progress = -1
	}
	t := &transferTask{
		Transfer:  item,
		run:       run,
		onDone:    onDone,
		onCleanup: onCleanup,
		totalSize: totalSize,
		ctx:       c,
		cancel:    cancel,
		speed:     ewma.NewMovingAverage(),
	}
	q.items = append(q.items, t)
	q.mu.Unlock()
	q.onChange()
	q.spawn(t, false)
	return item.ID
}

func (q *Transfers) Pause(id string) {
	q.mu.Lock()
	if i := slices.IndexFunc(q.items, func(t *transferTask) bool { return t.ID == id }); i >= 0 {
		if t := q.items[i]; t.Status == "active" && t.Direction == "download" && t.Progress >= 0 {
			t.Status = "paused"
			t.cancel()
		}
	}
	q.mu.Unlock()
	q.onChange()
}

func (q *Transfers) Resume(id string) {
	q.mu.RLock()
	var t *transferTask
	if i := slices.IndexFunc(q.items, func(t *transferTask) bool { return t.ID == id }); i >= 0 {
		if cand := q.items[i]; cand.Status == "paused" || cand.Status == "error" {
			t = cand
		}
	}
	q.mu.RUnlock()
	if t != nil {
		q.spawn(t, true)
	}
}

func (q *Transfers) Cancel(id string) {
	q.mu.Lock()
	var cleanup func()
	if i := slices.IndexFunc(q.items, func(t *transferTask) bool { return t.ID == id }); i >= 0 {
		if t := q.items[i]; t.Status == "active" || t.Status == "paused" || t.Status == "queued" {
			t.Status = "cancelled"
			t.Progress = max(0, t.Progress)
			t.cancel()
			cleanup = t.onCleanup
		}
	}
	q.mu.Unlock()
	if cleanup != nil {
		cleanup()
	}
	q.onChange()
}

func (q *Transfers) Clear() {
	q.mu.Lock()
	busy := func(s string) bool { return s == "active" || s == "paused" || s == "queued" }
	busyGroups := map[string]bool{}
	for _, t := range q.items {
		if t.Group != "" && busy(t.Status) {
			busyGroups[t.Group] = true
		}
	}
	q.items = slices.DeleteFunc(q.items, func(t *transferTask) bool {
		if t.Group != "" && busyGroups[t.Group] {
			return false
		}
		return !busy(t.Status)
	})
	q.mu.Unlock()
	q.onChange()
}

func (q *Transfers) SetMaxConcurrency(n int) {
	q.semMu.Lock()
	q.maxActive = max(1, n)
	q.semCond.Broadcast()
	q.semMu.Unlock()
}

func (q *Transfers) spawn(t *transferTask, resume bool) {
	go func() {
		q.semMu.Lock()
		for q.active >= q.maxActive {
			q.semCond.Wait()
		}
		q.active++
		q.semMu.Unlock()
		defer func() {
			q.semMu.Lock()
			q.active--
			q.semCond.Broadcast()
			q.semMu.Unlock()
		}()

		if resume {
			q.mu.RLock()
			prev := t.done
			q.mu.RUnlock()
			if prev != nil {
				<-prev
			}
		}

		q.mu.Lock()
		if resume && t.Status != "paused" && t.Status != "error" || !resume && t.Status == "cancelled" {
			q.mu.Unlock()
			return
		}
		if resume {
			t.ctx, t.cancel = context.WithCancel(context.Background())
		}
		done := make(chan struct{})
		t.done = done
		t.Status = "active"
		taskCtx := t.ctx
		q.mu.Unlock()
		defer close(done)
		q.onChange()

		r, err := t.run(taskCtx)
		if err == nil {
			func() {
				defer r.Body.Close()
				if r.StatusCode < 200 || r.StatusCode >= 300 {
					body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
					err = parseAPIError(r.StatusCode, body)
					return
				}
				lastNotify := time.Time{}
				for ev, readErr := range sse.Read(r.Body, nil) {
					if readErr != nil {
						err = readErr
						return
					}
					if ev.Type == "error" {
						err = parseAPIError(http.StatusBadGateway, []byte(ev.Data))
						return
					}
					var msg struct {
						Transferred int64 `json:"transferred"`
						Total       int64 `json:"total"`
					}
					if json.Unmarshal([]byte(ev.Data), &msg) != nil {
						continue
					}
					if msg.Total <= 0 {
						msg.Total = t.totalSize
					}
					now := time.Now()
					q.mu.Lock()
					if t.lastTime.IsZero() || msg.Transferred < t.lastBytes {
						t.lastTime, t.lastBytes = now, msg.Transferred
					} else if dt := now.Sub(t.lastTime); dt >= 200*time.Millisecond {
						t.speed.Add(float64(msg.Transferred-t.lastBytes) / dt.Seconds())
						t.lastTime, t.lastBytes = now, msg.Transferred
					}
					if t.Status == "active" {
						if bps := t.speed.Value(); bps > 0 {
							t.Speed = humanize.IBytes(uint64(bps)) + "/s"
						} else {
							t.Speed = ""
						}
						if msg.Total > 0 {
							t.Progress = min(99, int(100*msg.Transferred/msg.Total))
						} else {
							t.Progress = -1
						}
					}
					q.mu.Unlock()
					if now.Sub(lastNotify) > 100*time.Millisecond {
						lastNotify = now
						q.onChange()
					}
				}
			}()
		}
		if err == nil {
			err = taskCtx.Err()
		}

		q.mu.Lock()
		if t.Status == "active" {
			if err != nil {
				t.Status = "error"
				t.Progress = max(0, t.Progress)
			} else {
				t.Status = "complete"
				t.Progress = 100
			}
		}
		status := t.Status
		q.mu.Unlock()

		if t.onCleanup != nil && (status == "cancelled" || (err != nil && status != "paused")) {
			t.onCleanup()
		}
		if err != nil && status == "error" && q.onError != nil {
			q.onError(err)
		} else if status == "complete" && t.onDone != nil {
			t.onDone()
		}
		q.onChange()
	}()
}
