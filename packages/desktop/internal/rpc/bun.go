package rpc

import (
	"archive/zip"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

var ErrBunNotFound = errors.New("bun runtime not found")

func findBun() string {
	exe := "bun"
	if runtime.GOOS == "windows" {
		exe = "bun.exe"
	}
	ok := func(p string) bool { info, err := os.Stat(p); return err == nil && !info.IsDir() && info.Size() > 0 }
	cache, _ := os.UserCacheDir()
	if p := filepath.Join(cmp.Or(cache, os.TempDir()), "cf-fs-desktop", "bun", exe); ok(p) {
		return p
	}
	if os.Getenv("CF_FS_IGNORE_SYSTEM_BUN") != "" {
		return ""
	}
	if p, err := exec.LookPath("bun"); err == nil && p != "" {
		return p
	}
	var paths []string
	if home, _ := os.UserHomeDir(); home != "" {
		paths = append(paths, filepath.Join(home, ".bun", "bin", exe))
	}
	if runtime.GOOS != "windows" {
		paths = append(paths, "/opt/homebrew/bin/bun", "/usr/local/bin/bun")
	}
	for _, p := range paths {
		if ok(p) {
			return p
		}
	}
	return ""
}

func DownloadBun(onProgress func(done, total int64)) error {
	asset := map[string]string{
		"linux/amd64": "bun-linux-x64", "linux/arm64": "bun-linux-aarch64",
		"windows/amd64": "bun-windows-x64", "darwin/arm64": "bun-darwin-aarch64", "darwin/amd64": "bun-darwin-x64",
	}[runtime.GOOS+"/"+runtime.GOARCH]
	if asset == "" {
		return fmt.Errorf("unsupported platform: %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	resp, err := http.Get("https://github.com/oven-sh/bun/releases/latest/download/" + asset + ".zip")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download bun: HTTP %d", resp.StatusCode)
	}

	var buf bytes.Buffer
	chunk := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(chunk)
		if n > 0 {
			buf.Write(chunk[:n])
			if onProgress != nil {
				onProgress(int64(buf.Len()), resp.ContentLength)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		return fmt.Errorf("open bun archive: %w", err)
	}

	exe := "bun"
	if runtime.GOOS == "windows" {
		exe = "bun.exe"
	}
	cache, _ := os.UserCacheDir()
	raw, err := fs.ReadFile(zr, asset+"/"+exe)
	if err != nil {
		return err
	}
	target := filepath.Join(cmp.Or(cache, os.TempDir()), "cf-fs-desktop", "bun", exe)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp := target + ".tmp"
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, raw, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
