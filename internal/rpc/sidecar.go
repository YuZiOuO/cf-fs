package rpc

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Sidecar struct {
	Version string
	Client  *ClientWithResponses
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	done    chan error
	once    sync.Once
}

type loggingTransport struct{}

func (loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	res, err := http.DefaultTransport.RoundTrip(req)
	d := time.Since(start).Round(time.Millisecond)
	if err != nil {
		log.Printf("[rpc] %s %s -> err=%v (%s)", req.Method, req.URL.Path, err, d)
		return nil, err
	}
	log.Printf("[rpc] %s %s -> %d (%s)", req.Method, req.URL.Path, res.StatusCode, d)
	if res.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		_ = res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(body))
		log.Printf("[rpc]   %s", strings.TrimSpace(string(body)))
	}
	return res, nil
}

func Start() (*Sidecar, error) {
	if len(embeddedRPC) == 0 {
		return nil, errors.New("embedded cf-fs sidecar binary is empty")
	}
	sum := sha256.Sum256(embeddedRPC)
	tag := hex.EncodeToString(sum[:8])
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	dir := filepath.Join(cacheDir, "cf-fs-desktop", "sidecar", tag)
	target := filepath.Join(dir, embeddedName)
	if info, err := os.Stat(target); err != nil || info.Size() == 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		gz, err := gzip.NewReader(bytes.NewReader(embeddedRPC))
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(gz)
		_ = gz.Close()
		if err != nil {
			return nil, err
		}
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o755); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			if info, statErr := os.Stat(target); statErr != nil || info.Size() == 0 {
				return nil, err
			}
		}
	}
	cmd := exec.Command(target, "rpc")
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	m := &Sidecar{cmd: cmd, stdin: stdin, done: make(chan error, 1)}
	go func() { m.done <- cmd.Wait() }()
	type handshake struct {
		URL     string `json:"url"`
		Token   string `json:"token"`
		Version string `json:"version"`
	}
	resCh := make(chan struct {
		hello handshake
		err   error
	}, 1)
	go func() {
		var h handshake
		err := json.NewDecoder(stdout).Decode(&h)
		resCh <- struct {
			hello handshake
			err   error
		}{h, err}
	}()
	var baseURL, token string
	select {
	case res := <-resCh:
		if res.err != nil {
			_ = m.Close()
			return nil, fmt.Errorf("sidecar handshake: %w", res.err)
		}
		if res.hello.URL == "" || res.hello.Token == "" {
			_ = m.Close()
			return nil, errors.New("sidecar handshake missing URL or token")
		}
		baseURL, token, m.Version = strings.TrimRight(res.hello.URL, "/"), res.hello.Token, res.hello.Version
		log.Printf("[sidecar] ready %s", baseURL)
	case <-time.After(15 * time.Second):
		_ = m.Close()
		return nil, errors.New("sidecar handshake timed out")
	}
	m.Client, err = NewClientWithResponses(baseURL, WithHTTPClient(&http.Client{Transport: loggingTransport{}}), WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
		req.Header.Set("Authorization", "Bearer "+token)
		return nil
	}))
	if err != nil {
		_ = m.Close()
		return nil, err
	}
	return m, nil
}

func (m *Sidecar) Close() error {
	if m == nil {
		return nil
	}
	var result error
	m.once.Do(func() {
		_ = m.stdin.Close()
		select {
		case result = <-m.done:
		case <-time.After(5 * time.Second):
			_ = m.cmd.Process.Kill()
			result = <-m.done
		}
	})
	return result
}
