package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSSE(w http.ResponseWriter, transferred, total int64) {
	_, _ = fmt.Fprintf(w, "event: message\ndata: {\"transferred\":%d,\"total\":%d}\n\n", transferred, total)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func TestDownloadPauseResumeUsesIpull(t *testing.T) {
	data := bytes.Repeat([]byte("chunked download bytes"), 2000)
	half := len(data) / 2
	calls := 0
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			LocalPath string `json:"localPath"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		if calls == 1 {
			_ = os.WriteFile(body.LocalPath+".ipull", data[:half], 0600)
			writeSSE(w, int64(half), int64(len(data)))
			<-r.Context().Done()
			return
		}
		_ = os.Remove(body.LocalPath + ".ipull")
		_ = os.WriteFile(body.LocalPath, data, 0600)
		writeSSE(w, int64(len(data)), int64(len(data)))
	})
	local := filepath.Join(t.TempDir(), "download.bin")
	id := b.AddTransfer("download.bin", "download")
	err := b.DownloadFile(id, "tag", "/download.bin", local, int64(len(data)), func() {
		if b.Transfers()[0].Progress > 0 {
			b.PauseTransfer(id)
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pause error = %v", err)
	}
	if got := b.Transfers()[0]; got.Status != "paused" || got.Progress != 50 || !got.CanPause {
		t.Fatalf("paused transfer = %+v", got)
	}
	if _, err := os.Stat(local + ".ipull"); err != nil {
		t.Fatalf("ipull state missing: %v", err)
	}
	if err := b.ResumeTransfer(id, nil); err != nil {
		t.Fatal(err)
	}
	if got := b.Transfers()[0]; got.Status != "complete" || got.Progress != 100 {
		t.Fatalf("completed transfer = %+v", got)
	}
	written, err := os.ReadFile(local)
	if err != nil || !bytes.Equal(written, data) {
		t.Fatalf("final file mismatch: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestCancelDownloadRemovesPart(t *testing.T) {
	started := make(chan struct{})
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			LocalPath string `json:"localPath"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = os.WriteFile(body.LocalPath+".ipull", []byte("partial"), 0600)
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, 7, 100)
		close(started)
		<-r.Context().Done()
	})
	local := filepath.Join(t.TempDir(), "cancel.bin")
	id := b.AddTransfer("cancel.bin", "download")
	result := make(chan error, 1)
	go func() { result <- b.DownloadFile(id, "tag", "/cancel.bin", local, 100, nil) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	b.CancelTransfer(id)
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download did not stop")
	}
	if got := b.Transfers()[0]; got.Status != "cancelled" {
		t.Fatalf("status = %q", got.Status)
	}
	if _, err := os.Stat(local + ".ipull"); !os.IsNotExist(err) {
		t.Fatalf("part file remains: %v", err)
	}
	b.ClearTransfers()
	if len(b.Transfers()) != 0 {
		t.Fatal("cancelled transfer was not cleared")
	}
}

func TestUploadSSEProgressAndCancel(t *testing.T) {
	progressed := make(chan struct{}, 1)
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shell/upload" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE(w, 40, 100)
		<-r.Context().Done()
	})
	local := filepath.Join(t.TempDir(), "upload.bin")
	_ = os.WriteFile(local, []byte("upload content"), 0600)
	id := b.AddTransfer("upload.bin", "upload")
	result := make(chan error, 1)
	go func() {
		result <- b.UploadFile(id, "tag", "/upload.bin", local, func() {
			select {
			case progressed <- struct{}{}:
			default:
			}
		})
	}()
	select {
	case <-progressed:
	case <-time.After(5 * time.Second):
		t.Fatal("upload progress not received")
	}
	if got := b.Transfers()[0]; got.Status != "active" || got.Indeterminate || got.Progress != 40 {
		t.Fatalf("active upload = %+v", got)
	}
	b.CancelTransfer(id)
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel upload error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("upload did not stop")
	}
	if got := b.Transfers()[0]; got.Status != "cancelled" {
		t.Fatalf("cancelled upload = %+v", got)
	}
}

func TestUploadCompletesAfterSSE(t *testing.T) {
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shell/upload":
			w.Header().Set("Content-Type", "text/event-stream")
			writeSSE(w, 50, 100)
			writeSSE(w, 100, 100)
		case "/shell/ls":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	})
	local := filepath.Join(t.TempDir(), "upload.bin")
	_ = os.WriteFile(local, []byte("upload content"), 0600)
	id := b.AddTransfer("upload.bin", "upload")
	if err := b.UploadFile(id, "tag", "/upload.bin", local, nil); err != nil {
		t.Fatal(err)
	}
	if got := b.Transfers()[0]; got.Status != "complete" || got.Progress != 100 || got.Indeterminate {
		t.Fatalf("upload after SSE = %+v", got)
	}
}

func TestCancelledQueuedTransferSkipsHTTPAndStatusReindexes(t *testing.T) {
	calls := 0
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) { calls++ })
	completed := b.AddTransfer("done", "upload")
	b.SetTransfer(completed, "complete", 1, 1)
	id := b.AddTransfer("queued", "upload")
	b.SetTransfer(id, "queued", 0, 0)
	b.ClearTransfers()
	if b.TransferStatus(completed) != "" || b.TransferStatus(id) != "queued" {
		t.Fatalf("status after clear: %q, %q", b.TransferStatus(completed), b.TransferStatus(id))
	}
	b.CancelTransfer(id)
	if err := b.UploadFile(id, "tag", "/file", "unused", nil); err != nil {
		t.Fatal(err)
	}
	if b.TransferStatus(id) != "cancelled" || calls != 0 {
		t.Fatalf("cancelled transfer: status=%q, calls=%d", b.TransferStatus(id), calls)
	}
}
