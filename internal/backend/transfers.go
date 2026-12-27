package backend

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"cf-fs-desktop/internal/rpc"

	"github.com/VividCortex/ewma"
	"github.com/dustin/go-humanize"
)

type transferTask struct {
	ctx        context.Context
	cancel     context.CancelFunc
	tag        string
	remotePath string
	localPath  string
	partPath   string
	totalSize  int64
	lastBytes  int64
	lastTime   time.Time
	speed      ewma.MovingAverage
	done       chan struct{}
	cancelled  bool
}

func (b *Client) Transfers() []Transfer {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return slices.Clone(b.transfers)
}

func (b *Client) TransferStatus(id string) string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if i, ok := b.transferIndex[id]; ok {
		return b.transfers[i].Status
	}
	return ""
}

func transferBusy(status string) bool {
	return status == "active" || status == "paused" || status == "queued"
}

func (b *Client) AddTransfer(name, direction string, group ...string) string {
	c, cancel := context.WithCancel(context.Background())
	grp := ""
	if len(group) > 0 {
		grp = group[0]
	}
	b.mu.Lock()
	b.transferSeq++
	id := fmt.Sprintf("tx-%d", b.transferSeq)
	if b.transferTasks == nil {
		b.transferTasks = make(map[string]*transferTask)
		b.transferIndex = make(map[string]int)
	}
	b.transferTasks[id] = &transferTask{ctx: c, cancel: cancel, speed: ewma.NewMovingAverage()}
	b.transferIndex[id] = len(b.transfers)
	b.transfers = append(b.transfers, Transfer{ID: id, Name: name, Direction: direction, Group: grp, Status: "active", Indeterminate: direction == "upload"})
	b.mu.Unlock()
	return id
}

func (b *Client) SetTransfer(id, status string, done, total int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.transfers {
		if b.transfers[i].ID != id || b.transfers[i].Status == "paused" || b.transfers[i].Status == "cancelled" {
			continue
		}
		b.transfers[i].Status = status
		if total > 0 {
			b.transfers[i].Progress = int(100 * done / total)
		}
		if status == "complete" {
			b.transfers[i].Progress = 100
			b.transfers[i].Indeterminate = false
		}
	}
}

func (b *Client) finishTransfer(id string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.transfers {
		if b.transfers[i].ID != id || b.transfers[i].Status != "active" {
			continue
		}
		if err != nil {
			b.transfers[i].Status = "error"
		} else {
			b.transfers[i].Status = "complete"
			b.transfers[i].Progress = 100
		}
		b.transfers[i].Indeterminate = false
		b.transfers[i].CanPause = false
	}
}

func (b *Client) PauseTransfer(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.transfers {
		if b.transfers[i].ID == id && b.transfers[i].Status == "active" && b.transfers[i].CanPause {
			b.transfers[i].Status = "paused"
			b.transferTasks[id].cancel()
		}
	}
}

func (b *Client) CancelTransfer(id string) {
	b.mu.Lock()
	var partPath string
	for i := range b.transfers {
		if b.transfers[i].ID == id && transferBusy(b.transfers[i].Status) {
			b.transfers[i].Status = "cancelled"
			b.transfers[i].CanPause = false
			b.transfers[i].Indeterminate = false
			b.transferTasks[id].cancelled = true
			b.transferTasks[id].cancel()
			partPath = b.transferTasks[id].partPath
		}
	}
	b.mu.Unlock()
	if partPath != "" {
		_ = os.Remove(partPath)
	}
}

func (b *Client) ClearTransfers() {
	b.mu.Lock()
	defer b.mu.Unlock()
	busyGroups := map[string]bool{}
	for _, v := range b.transfers {
		if v.Group != "" && transferBusy(v.Status) {
			busyGroups[v.Group] = true
		}
	}
	b.transfers = slices.DeleteFunc(b.transfers, func(v Transfer) bool {
		if v.Group != "" && busyGroups[v.Group] {
			return false
		}
		if v.Status == "complete" || v.Status == "cancelled" || v.Status == "error" {
			delete(b.transferTasks, v.ID)
			return true
		}
		return false
	})
	clear(b.transferIndex)
	for i, transfer := range b.transfers {
		b.transferIndex[transfer.ID] = i
	}
}

func (b *Client) readTransferSSE(id string, totalHint int64, r *http.Response, progress func()) error {
	defer r.Body.Close()
	if err := b.checkHTTP(r); err != nil {
		return err
	}
	s := bufio.NewScanner(r.Body)
	s.Buffer(make([]byte, 4096), 1024*1024)
	event := "message"
	for s.Scan() {
		line := s.Text()
		if line == "" {
			event = "message"
			continue
		}
		if name, ok := strings.CutPrefix(line, "event:"); ok {
			event = strings.TrimSpace(name)
			continue
		}
		payload, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		raw := []byte(strings.TrimSpace(payload))
		if event == "error" {
			return b.checkResponse(http.StatusBadGateway, raw)
		}
		if id == "" {
			continue
		}
		var ev struct {
			Transferred int64 `json:"transferred"`
			Total       int64 `json:"total"`
		}
		if json.Unmarshal(raw, &ev) != nil {
			continue
		}
		if ev.Total <= 0 {
			ev.Total = totalHint
		}
		now := time.Now()
		b.mu.Lock()
		speed := ""
		if task := b.transferTasks[id]; task != nil {
			if task.lastTime.IsZero() || ev.Transferred < task.lastBytes {
				task.lastTime, task.lastBytes = now, ev.Transferred
			} else if dt := now.Sub(task.lastTime); dt >= 200*time.Millisecond {
				task.speed.Add(float64(ev.Transferred-task.lastBytes) / dt.Seconds())
				task.lastTime, task.lastBytes = now, ev.Transferred
			}
			if bps := task.speed.Value(); bps > 0 {
				speed = humanize.IBytes(uint64(bps)) + "/s"
			}
		}
		for i := range b.transfers {
			if b.transfers[i].ID == id && b.transfers[i].Status == "active" {
				b.transfers[i].Speed = speed
				if ev.Total > 0 {
					b.transfers[i].Indeterminate = false
					b.transfers[i].Progress = min(99, int(100*ev.Transferred/ev.Total))
				} else {
					b.transfers[i].Indeterminate = true
				}
			}
		}
		b.mu.Unlock()
		if progress != nil {
			progress()
		}
	}
	return s.Err()
}

func (b *Client) UploadFile(id, tag, remotePath, localPath string, progress func()) (err error) {
	b.acquireTransfer()
	defer b.releaseTransfer()
	b.mu.Lock()
	task := b.transferTasks[id]
	if i, ok := b.transferIndex[id]; !ok || b.transfers[i].Status == "cancelled" {
		b.mu.Unlock()
		return nil
	}
	task.tag, task.remotePath, task.localPath = tag, remotePath, localPath
	wasQueued := false
	for i := range b.transfers {
		if b.transfers[i].ID == id && b.transfers[i].Status != "cancelled" {
			wasQueued = b.transfers[i].Status == "queued"
			b.transfers[i].Status = "active"
			b.transfers[i].Indeterminate = true
		}
	}
	b.mu.Unlock()
	if wasQueued && progress != nil {
		progress()
	}
	defer func() { b.finishTransfer(id, err) }()
	r, err := b.rpcClient.ShellUpload(task.ctx, rpc.ShellUploadJSONRequestBody{
		Tag:       tag,
		Path:      remotePath,
		LocalPath: localPath,
	})
	if err != nil {
		return err
	}
	if err := b.readTransferSSE(id, 0, r, progress); err != nil {
		return err
	}
	b.finishTransfer(id, nil)
	if progress != nil {
		progress()
	}
	return nil
}

func (b *Client) DownloadFile(id, tag, remotePath, localPath string, totalSize int64, progress func()) error {
	b.acquireTransfer()
	defer b.releaseTransfer()
	b.mu.Lock()
	task := b.transferTasks[id]
	if i, ok := b.transferIndex[id]; !ok || b.transfers[i].Status == "cancelled" {
		b.mu.Unlock()
		return nil
	}
	task.tag, task.remotePath, task.localPath, task.partPath, task.totalSize = tag, remotePath, localPath, localPath+".ipull", totalSize
	task.done = make(chan struct{})
	for i := range b.transfers {
		if b.transfers[i].ID == id && b.transfers[i].Status != "cancelled" {
			b.transfers[i].Status = "active"
			b.transfers[i].CanPause = totalSize > 0
			b.transfers[i].Indeterminate = totalSize <= 0
		}
	}
	b.mu.Unlock()
	if progress != nil {
		progress()
	}
	return b.downloadTransfer(id, task, progress)
}

func (b *Client) ResumeTransfer(id string, progress func()) error {
	b.acquireTransfer()
	defer b.releaseTransfer()
	b.mu.Lock()
	task := b.transferTasks[id]
	if task != nil && b.transfers[b.transferIndex[id]].Status == "cancelled" {
		b.mu.Unlock()
		return nil
	}
	if task == nil || task.done == nil {
		b.mu.Unlock()
		return errors.New("download cannot be resumed")
	}
	paused := false
	for i := range b.transfers {
		if b.transfers[i].ID == id && b.transfers[i].Status == "paused" {
			paused = true
		}
	}
	if !paused {
		b.mu.Unlock()
		return errors.New("download is not paused")
	}
	done := task.done
	b.mu.Unlock()
	<-done
	b.mu.Lock()
	for i := range b.transfers {
		if b.transfers[i].ID == id && b.transfers[i].Status == "paused" {
			task.ctx, task.cancel = context.WithCancel(context.Background())
			task.done = make(chan struct{})
			b.transfers[i].Status = "active"
			b.mu.Unlock()
			if progress != nil {
				progress()
			}
			return b.downloadTransfer(id, task, progress)
		}
	}
	b.mu.Unlock()
	return nil
}

func (b *Client) downloadTransfer(id string, task *transferTask, progress func()) (err error) {
	defer close(task.done)
	defer func() {
		b.finishTransfer(id, err)
		b.mu.RLock()
		paused := false
		for _, t := range b.transfers {
			if t.ID == id {
				paused = t.Status == "paused"
			}
		}
		removePart := task.cancelled || (err != nil && !paused)
		b.mu.RUnlock()
		if removePart {
			_ = os.Remove(task.partPath)
		}
	}()
	r, err := b.rpcClient.ShellDownload(task.ctx, rpc.ShellDownloadJSONRequestBody{
		Tag:       task.tag,
		Path:      task.remotePath,
		LocalPath: task.localPath,
	})
	if err != nil {
		return err
	}
	if err := b.readTransferSSE(id, task.totalSize, r, progress); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := task.ctx.Err(); err != nil {
		return err
	}
	for i := range b.transfers {
		if b.transfers[i].ID == id {
			b.transfers[i].Status = "complete"
			b.transfers[i].Progress = 100
			b.transfers[i].Indeterminate = false
			b.transfers[i].CanPause = false
		}
	}
	return nil
}

func (b *Client) acquireTransfer() {
	b.transferMu.Lock()
	for b.activeTransfers >= b.maxTransfers {
		b.transferCond.Wait()
	}
	b.activeTransfers++
	b.transferMu.Unlock()
}
func (b *Client) releaseTransfer() {
	b.transferMu.Lock()
	b.activeTransfers--
	b.transferCond.Broadcast()
	b.transferMu.Unlock()
}
func (b *Client) SetMaxTransfers(n int) {
	if n < 1 {
		n = 1
	}
	b.transferMu.Lock()
	b.maxTransfers = n
	b.transferCond.Broadcast()
	b.transferMu.Unlock()
}
func (b *Client) MaxTransfers() int {
	b.transferMu.Lock()
	defer b.transferMu.Unlock()
	return b.maxTransfers
}
