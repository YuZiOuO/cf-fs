package backend

import (
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"cf-fs-desktop/internal/rpc"
)

func (b *Client) Files() []File {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return slices.Clone(b.files)
}
func (b *Client) HasDir(tag, dir string) bool {
	if dir == "/" {
		return true
	}
	for _, f := range b.Files() {
		if f.InstanceID == tag && f.Path == dir && f.Dir {
			return true
		}
	}
	return false
}

func (b *Client) ListDir(tag, dir string) ([]File, error) {
	b.mu.RLock()
	epoch := b.epoch
	b.mu.RUnlock()
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellLsWithResponse(c, rpc.ShellLsJSONRequestBody{Tag: tag, Path: dir})
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty directory response")
	}
	files := make([]File, 0, len(*r.JSON200))
	for _, v := range *r.JSON200 {
		modified := float64(v.ModifiedTime)
		if modified > 1e11 {
			modified /= 1000
		}
		p := path.Join(dir, v.Name)
		files = append(files, File{ID: p, InstanceID: tag, Path: p, Dir: v.Kind == rpc.Dir, Size: int64(v.Size), Modified: time.Unix(int64(modified), 0)})
	}
	b.mu.Lock()
	if b.epoch != epoch {
		b.mu.Unlock()
		return nil, errors.New("session changed")
	}
	b.files = append(slices.DeleteFunc(b.files, func(f File) bool { return f.InstanceID == tag && path.Dir(f.Path) == dir }), files...)
	b.mu.Unlock()
	return files, nil
}

func (b *Client) NewFolder(tag, dir, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return errors.New("enter a folder name")
	}
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellMkdirWithResponse(c, rpc.ShellMkdirJSONRequestBody{Tag: tag, Path: path.Join(dir, name)})
	if err := b.check(r, err); err != nil {
		return err
	}
	_, err = b.ListDir(tag, dir)
	return err
}

func (b *Client) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return errors.New("enter a file name")
	}
	for _, f := range b.Files() {
		if f.ID == id {
			c, cancel := ctx()
			defer cancel()
			r, err := b.rpcClient.ShellMvWithResponse(c, rpc.ShellMvJSONRequestBody{Tag: f.InstanceID, From: f.Path, To: path.Join(path.Dir(f.Path), name)})
			if err := b.check(r, err); err != nil {
				return err
			}
			_, err = b.ListDir(f.InstanceID, path.Dir(f.Path))
			return err
		}
	}
	return errors.New("file not found")
}

func (b *Client) Move(tag string, ids []string, dest string) error {
	if _, err := b.ListDir(tag, dest); err != nil {
		return err
	}
	for _, id := range ids {
		to := path.Join(dest, path.Base(id))
		c, cancel := ctx()
		r, err := b.rpcClient.ShellMvWithResponse(c, rpc.ShellMvJSONRequestBody{Tag: tag, From: id, To: to})
		cancel()
		if err := b.check(r, err); err != nil {
			return err
		}
		if _, err := b.ListDir(tag, path.Dir(id)); err != nil {
			return err
		}
		if path.Dir(to) != path.Dir(id) {
			if _, err := b.ListDir(tag, path.Dir(to)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Client) Copy(tag string, ids []string, dest string) error {
	if _, err := b.ListDir(tag, dest); err != nil {
		return err
	}
	recursive := true
	for _, id := range ids {
		to := path.Join(dest, path.Base(id))
		c, cancel := ctx()
		r, err := b.rpcClient.ShellCpWithResponse(c, rpc.ShellCpJSONRequestBody{Tag: tag, From: id, To: to, Recursive: &recursive})
		cancel()
		if err := b.check(r, err); err != nil {
			return err
		}
		if _, err := b.ListDir(tag, path.Dir(to)); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) Delete(tag string, ids []string) error {
	for _, id := range ids {
		dir := false
		for _, f := range b.Files() {
			if f.ID == id {
				dir = f.Dir
				break
			}
		}
		c, cancel := ctx()
		r, err := b.rpcClient.ShellRmWithResponse(c, rpc.ShellRmJSONRequestBody{Tag: tag, Path: id, Recursive: &dir})
		cancel()
		if err := b.check(r, err); err != nil {
			return err
		}
		if _, err := b.ListDir(tag, path.Dir(id)); err != nil {
			return err
		}
	}
	return nil
}

func CleanPath(p string) string {
	if p == "" {
		return "/"
	}
	return path.Clean("/" + strings.TrimPrefix(p, "/"))
}
