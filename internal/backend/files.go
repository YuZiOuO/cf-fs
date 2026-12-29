package backend

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"
	"time"

	"cf-fs-desktop/internal/rpc"

	"github.com/samber/lo"
)

type File struct {
	InstanceID, Path string
	Dir              bool
	Size             int64
	Modified         time.Time
}

type Share struct {
	Paths []string
	Exp   time.Time
}

func (b *Client) ListDir(ctx context.Context, tag, dir string) ([]File, error) {
	r, err := check(b.rpcClient.ShellLsWithResponse(ctx, rpc.ShellLsJSONRequestBody{Tag: tag, Path: dir}))
	if err != nil {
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
	_, err := check(b.rpcClient.ShellMkdirWithResponse(context.Background(), rpc.ShellMkdirJSONRequestBody{Tag: tag, Path: path.Join(dir, name)}))
	return err
}

func (b *Client) Rename(tag, filePath, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return errors.New("enter a file name")
	}
	_, err := check(b.rpcClient.ShellMvWithResponse(context.Background(), rpc.ShellMvJSONRequestBody{Tag: tag, From: filePath, To: path.Join(path.Dir(filePath), name)}))
	return err
}

func (b *Client) Move(tag string, paths []string, dest string) error {
	for _, p := range paths {
		to := path.Join(dest, path.Base(p))
		if _, err := check(b.rpcClient.ShellMvWithResponse(context.Background(), rpc.ShellMvJSONRequestBody{Tag: tag, From: p, To: to})); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) Copy(tag string, paths []string, dest string) error {
	for _, p := range paths {
		to := path.Join(dest, path.Base(p))
		if _, err := check(b.rpcClient.ShellCpWithResponse(context.Background(), rpc.ShellCpJSONRequestBody{Tag: tag, From: p, To: to, Recursive: new(true)})); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) Delete(tag string, files []File) error {
	for _, f := range files {
		if _, err := check(b.rpcClient.ShellRmWithResponse(context.Background(), rpc.ShellRmJSONRequestBody{Tag: tag, Path: f.Path, Recursive: new(f.Dir)})); err != nil {
			return err
		}
	}
	return nil
}

func (b *Client) CreateShare(inst Instance, files []File, ttl int, unlisted ...bool) (string, error) {
	if len(files) == 0 {
		return "", errors.New("no files to share")
	}
	paths := lo.Map(files, func(f File, _ int) string { return f.Path })
	isUnlisted := len(unlisted) > 0 && unlisted[0]
	r, err := check(b.rpcClient.ShellShareCreateWithResponse(context.Background(), rpc.ShellShareCreateJSONRequestBody{
		Tag: inst.Tag, Paths: paths, Ttl: &ttl, Unlisted: &isUnlisted,
	}))
	if err != nil {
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

func (b *Client) ListShares(ctx context.Context, tag string) ([]Share, error) {
	r, err := check(b.rpcClient.ShellShareListWithResponse(ctx, rpc.ShellShareListJSONRequestBody{Tag: tag}))
	if err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty shares response")
	}
	return lo.Map(*r.JSON200, func(item struct {
		Exp   float32  `json:"exp"`
		Paths []string `json:"paths"`
	}, _ int) Share {
		return Share{Paths: item.Paths, Exp: time.Unix(int64(item.Exp), 0)}
	}), nil
}
