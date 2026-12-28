package backend

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"cf-fs-desktop/internal/rpc"
)

func (b *Client) ListDir(tag, dir string) ([]File, error) {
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
		files = append(files, File{InstanceID: tag, Path: p, Dir: v.Kind == rpc.Dir, Size: int64(v.Size), Modified: time.Unix(int64(modified), 0)})
	}
	return files, nil
}

func (b *Client) CreateDir(tag, dir, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return errors.New("enter a folder name")
	}
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellMkdirWithResponse(c, rpc.ShellMkdirJSONRequestBody{Tag: tag, Path: path.Join(dir, name)})
	return b.check(r, err)
}

func (b *Client) Rename(tag, filePath, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return errors.New("enter a file name")
	}
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellMvWithResponse(c, rpc.ShellMvJSONRequestBody{Tag: tag, From: filePath, To: path.Join(path.Dir(filePath), name)})
	return b.check(r, err)
}

func (b *Client) Move(tag string, paths []string, dest string) error {
	for _, p := range paths {
		to := path.Join(dest, path.Base(p))
		c, cancel := ctx()
		r, err := b.rpcClient.ShellMvWithResponse(c, rpc.ShellMvJSONRequestBody{Tag: tag, From: p, To: to})
		cancel()
		if err := b.check(r, err); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) Copy(tag string, paths []string, dest string) error {
	recursive := true
	for _, p := range paths {
		to := path.Join(dest, path.Base(p))
		c, cancel := ctx()
		r, err := b.rpcClient.ShellCpWithResponse(c, rpc.ShellCpJSONRequestBody{Tag: tag, From: p, To: to, Recursive: &recursive})
		cancel()
		if err := b.check(r, err); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) Delete(tag string, files []File) error {
	for _, f := range files {
		dir := f.Dir
		c, cancel := ctx()
		r, err := b.rpcClient.ShellRmWithResponse(c, rpc.ShellRmJSONRequestBody{Tag: tag, Path: f.Path, Recursive: &dir})
		cancel()
		if err := b.check(r, err); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) Upload(c context.Context, tag, remotePath, localPath string) (*http.Response, error) {
	return b.rpcClient.ShellUpload(c, rpc.ShellUploadJSONRequestBody{
		Tag: tag, Path: remotePath, LocalPath: localPath,
	})
}

func (b *Client) Download(c context.Context, tag, remotePath, localPath string) (*http.Response, error) {
	return b.rpcClient.ShellDownload(c, rpc.ShellDownloadJSONRequestBody{
		Tag: tag, Path: remotePath, LocalPath: localPath,
	})
}

func (b *Client) CreateShare(inst Instance, files []File, ttl int, unlisted ...bool) (string, error) {
	if len(files) == 0 {
		return "", errors.New("no files to share")
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	isUnlisted := len(unlisted) > 0 && unlisted[0]
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellShareCreateWithResponse(c, rpc.ShellShareCreateJSONRequestBody{
		Tag: inst.Tag, Paths: paths, Ttl: &ttl, Unlisted: &isUnlisted,
	})
	if err := b.check(r, err); err != nil {
		return "", err
	}
	if r.JSON200 == nil {
		return "", errors.New("empty share response")
	}
	base := inst.URL
	if base == "" {
		base = "https://" + inst.WorkerID + ".workers.dev"
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	basePath := strings.TrimSuffix(u.Path, "/")
	q := u.Query()
	q.Set("token", r.JSON200.Token)
	if len(files) == 1 {
		u.Path = path.Join(basePath, files[0].Path)
		if files[0].Dir {
			u.Path += "/"
		} else if !isUnlisted {
			q.Set("download", "")
		}
	} else {
		u.Path = basePath + "/"
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (b *Client) ListShares(tag string) ([]Share, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellShareListWithResponse(c, rpc.ShellShareListJSONRequestBody{Tag: tag})
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty shares response")
	}
	shares := make([]Share, 0, len(*r.JSON200))
	for _, item := range *r.JSON200 {
		shares = append(shares, Share{Paths: item.Paths, Exp: time.Unix(int64(item.Exp), 0)})
	}
	return shares, nil
}
