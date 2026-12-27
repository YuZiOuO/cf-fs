package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/VividCortex/ewma"
	"github.com/dustin/go-humanize"
	"github.com/tmaxmax/go-sse"
)

type Transfers struct {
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

func NewTransfers(onChange func(), onError func(error)) *Transfers {
	q := &Transfers{onChange: onChange, onError: onError, maxActive: 2}
	q.semCond = sync.NewCond(&q.semMu)
	return q
}

func (q *Transfers) List() []Transfer {
	q.mu.RLock()
	defer q.mu.RUnlock()
	out := make([]Transfer, len(q.items))
	for i, t := range q.items {
		out[i] = t.Transfer
	}
	return out
}

func (q *Transfers) Enqueue(item Transfer, totalSize int64, run func(context.Context) (*http.Response, error), onDone, onCleanup func()) string {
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
	if q.onChange != nil {
		q.onChange()
	}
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
	if q.onChange != nil {
		q.onChange()
	}
}

func (q *Transfers) Resume(id string) {
	q.mu.RLock()
	i := slices.IndexFunc(q.items, func(t *transferTask) bool { return t.ID == id })
	var t *transferTask
	if i >= 0 && q.items[i].Status == "paused" {
		t = q.items[i]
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
	if q.onChange != nil {
		q.onChange()
	}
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
	if q.onChange != nil {
		q.onChange()
	}
}

func (q *Transfers) SetMax(n int) {
	if n < 1 {
		n = 1
	}
	q.semMu.Lock()
	q.maxActive = n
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
		if resume && t.Status != "paused" || !resume && t.Status == "cancelled" {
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
		if q.onChange != nil {
			q.onChange()
		}

		var err error
		if r, reqErr := t.run(taskCtx); reqErr != nil {
			err = reqErr
		} else if sseErr := q.readSSE(t, r); sseErr != nil {
			err = sseErr
		} else {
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
		if q.onChange != nil {
			q.onChange()
		}
	}()
}

func (q *Transfers) readSSE(t *transferTask, r *http.Response) error {
	defer r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		return checkResponse(r.StatusCode, body)
	}
	lastNotify := time.Time{}
	for ev, err := range sse.Read(r.Body, nil) {
		if err != nil {
			return err
		}
		if ev.Type == "error" {
			return checkResponse(http.StatusBadGateway, []byte(ev.Data))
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
		if time.Since(lastNotify) > 100*time.Millisecond {
			lastNotify = now
			if q.onChange != nil {
				q.onChange()
			}
		}
	}
	return nil
}
