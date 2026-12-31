package backend

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"cf-fs-desktop/internal/rpc"

	"github.com/samber/lo"
)

type Account struct {
	ID, Name string
}

type Instance struct {
	Tag, URL, Username, WorkerID, Version string
	Mounts                                []Mount
	Domains                               []string
}

type Mount struct {
	Path, Kind, Name, Bucket, Container, Endpoint, AccessKeyID, AccessKeySecret, Region, ConnectionString string
}

type Certificate struct {
	ID, ExpiresOn string
}

var ErrUnauthorized = errors.New("unauthorized")

// APIError is a structured error returned by the sidecar RPC API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return "API error"
	}
	message := strings.TrimSpace(e.Message)
	var label string
	switch strings.ToUpper(e.Code) {
	case "ENOENT":
		label = "Not found"
	case "EACCES":
		label = "Permission denied"
	case "EEXIST":
		label = "Already exists"
	case "ENOTDIR":
		label = "Not a directory"
	case "EISDIR":
		label = "Is a directory"
	case "ENOTEMPTY":
		label = "Directory not empty"
	case "EXDEV":
		label = "Cross-device operation not permitted"
	case "EBUSY":
		label = "Resource busy"
	case "EINVAL":
		label = "Invalid argument"
	case "EIO":
		label = "I/O error"
	}
	if label != "" {
		if message != "" {
			return label + ": " + message
		}
		return label
	}
	if message != "" {
		return message
	}
	if e.Code != "" {
		return strings.ReplaceAll(strings.ToLower(e.Code), "_", " ")
	}
	if text := http.StatusText(e.Status); text != "" {
		return text
	}
	return fmt.Sprintf("API error (%d)", e.Status)
}

func (e *APIError) Is(target error) bool {
	return e != nil && target == ErrUnauthorized && (e.Status == http.StatusUnauthorized || strings.EqualFold(e.Code, "UNAUTHORIZED"))
}

type Client struct {
	Version   string
	rpcClient *rpc.ClientWithResponses
}

func New(c *rpc.ClientWithResponses) *Client {
	return &Client{rpcClient: c}
}

func check[R interface {
	StatusCode() int
	GetBody() []byte
}](r R, err error) (R, error) {
	if err != nil {
		return r, err
	}
	if status := r.StatusCode(); status < 200 || status >= 300 {
		return r, parseAPIError(status, r.GetBody())
	}
	return r, nil
}

func (b *Client) AuthStatus() (bool, Account, error) {
	r, err := check(b.rpcClient.AuthStatusWithBodyWithResponse(context.Background(), "application/json", nil))
	if err != nil {
		return false, Account{}, err
	}
	if r.JSON200 == nil {
		return false, Account{}, errors.New("empty auth status")
	}
	var account Account
	if r.JSON200.Account != nil {
		account = Account{ID: r.JSON200.Account.Id, Name: r.JSON200.Account.Name}
	}
	return r.JSON200.Authenticated, account, nil
}

func (b *Client) ListAccounts() ([]Account, error) {
	r, err := check(b.rpcClient.AuthAccountsWithBodyWithResponse(context.Background(), "application/json", nil))
	if err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty accounts response")
	}
	return lo.Map(*r.JSON200, func(a struct {
		Id   string `json:"id"`
		Name string `json:"name"`
	}, _ int) Account {
		return Account{ID: a.Id, Name: a.Name}
	}), nil
}

func (b *Client) SelectAccount(account Account) error {
	_, err := check(b.rpcClient.AuthSelectAccountWithResponse(context.Background(), rpc.AuthSelectAccountJSONRequestBody{Id: account.ID, Name: account.Name}))
	return err
}

func (b *Client) Login() (string, error) {
	r, err := check(b.rpcClient.AuthLoginWithBodyWithResponse(context.Background(), "application/json", nil))
	if err != nil {
		return "", err
	}
	if r.JSON200 == nil {
		return "", errors.New("empty login response")
	}
	if r.JSON200.Url == nil {
		return "", nil
	}
	return *r.JSON200.Url, nil
}

func (b *Client) Logout() error {
	_, err := check(b.rpcClient.AuthLogoutWithBodyWithResponse(context.Background(), "application/json", nil))
	return err
}

func (b *Client) ListInstances() ([]Instance, error) {
	r, err := check(b.rpcClient.InstancesListWithBodyWithResponse(context.Background(), "application/json", nil))
	if err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty instances list")
	}
	instances := make([]Instance, 0, len(*r.JSON200))
	for _, item := range *r.JSON200 {
		instances = append(instances, Instance{Tag: item.Tag, URL: item.Url, WorkerID: item.Worker, Version: item.Version, Domains: item.CustomDomains})
	}
	return instances, nil
}

func (b *Client) Deploy(tag, user, password string) (Instance, error) {
	body := rpc.InstancesDeployJSONRequestBody{Tag: tag}
	if user != "" && password != "" {
		body.BasicAuth = &struct {
			Password string `json:"password"`
			Username string `json:"username"`
		}{Username: user, Password: password}
	}
	r, err := check(b.rpcClient.InstancesDeployWithResponse(context.Background(), body))
	if err != nil {
		return Instance{}, err
	}
	if r.JSON200 == nil {
		return Instance{}, errors.New("empty deploy response")
	}
	return Instance{
		Tag: r.JSON200.Tag, URL: r.JSON200.Url,
		WorkerID: r.JSON200.Worker, Version: r.JSON200.Version,
		Username: user, Domains: r.JSON200.CustomDomains,
	}, nil
}

func (b *Client) Destroy(id string) error {
	_, err := check(b.rpcClient.InstancesDestroyWithResponse(context.Background(), rpc.InstancesDestroyJSONRequestBody{Tag: id}))
	return err
}

func (b *Client) ListMounts(ctx context.Context, tag string) ([]Mount, error) {
	r, err := check(b.rpcClient.ShellFindmntWithResponse(ctx, rpc.ShellFindmntJSONRequestBody{Tag: tag}))
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Type, Path, Bucket, Binding, Endpoint, Region, Container string
	}
	if err := json.Unmarshal(r.Body, &raw); err != nil {
		return nil, err
	}
	mounts := make([]Mount, 0, len(raw))
	for _, v := range raw {
		switch v.Type {
		case "r2":
			mounts = append(mounts, Mount{Path: v.Path, Kind: "R2", Bucket: v.Bucket, Name: v.Binding})
		case "s3":
			mounts = append(mounts, Mount{Path: v.Path, Kind: "S3", Bucket: v.Bucket, Endpoint: v.Endpoint, Region: v.Region})
		case "azure":
			mounts = append(mounts, Mount{Path: v.Path, Kind: "Azure", Container: v.Container})
		}
	}
	return mounts, nil
}

func (b *Client) Mount(tag string, m Mount) error {
	var body rpc.ShellMountJSONBody
	switch strings.ToUpper(m.Kind) {
	case "R2":
		var name *string
		if n := strings.TrimSpace(m.Name); n != "" {
			name = &n
		}
		if err := body.FromShellMountJSONBody0(rpc.ShellMountJSONBody0{Tag: tag, Path: m.Path, Type: "r2", Name: name}); err != nil {
			return err
		}
	case "S3":
		var region *string
		if m.Region != "" {
			region = &m.Region
		}
		if err := body.FromShellMountJSONBody1(rpc.ShellMountJSONBody1{Tag: tag, Path: m.Path, Type: "s3", Bucket: m.Bucket, Endpoint: m.Endpoint, AccessKeyId: m.AccessKeyID, AccessKeySecret: m.AccessKeySecret, Region: region}); err != nil {
			return err
		}
	case "AZURE":
		if err := body.FromShellMountJSONBody2(rpc.ShellMountJSONBody2{Tag: tag, Path: m.Path, Type: "azure", Container: m.Container, ConnectionString: m.ConnectionString}); err != nil {
			return err
		}
	}
	_, err := check(b.rpcClient.ShellMountWithResponse(context.Background(), rpc.ShellMountJSONRequestBody(body)))
	return err
}

func (b *Client) Unmount(tag, mountPath string) error {
	_, err := check(b.rpcClient.ShellUmountWithResponse(context.Background(), rpc.ShellUmountJSONRequestBody{Tag: tag, Path: mountPath}))
	return err
}

func (b *Client) AttachDomain(tag, host string) error {
	_, err := check(b.rpcClient.DomainsAttachWithResponse(context.Background(), rpc.DomainsAttachJSONRequestBody{Tag: tag, Hostname: host}))
	return err
}

func (b *Client) DetachDomain(host string) error {
	_, err := check(b.rpcClient.DomainsDetachWithResponse(context.Background(), rpc.DomainsDetachJSONRequestBody{Hostname: host}))
	return err
}

func (b *Client) ListCertificates(ctx context.Context, host string) ([]Certificate, error) {
	r, err := check(b.rpcClient.DomainsListCertificatesWithResponse(ctx, rpc.DomainsListCertificatesJSONRequestBody{Hostname: host}))
	if err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty certificates list")
	}
	return lo.Map(*r.JSON200, func(v struct {
		ExpiresOn string `json:"expiresOn"`
		Id        string `json:"id"`
	}, _ int) Certificate {
		return Certificate{ID: v.Id, ExpiresOn: v.ExpiresOn}
	}), nil
}

func (b *Client) IssueCertificate(host string) ([]byte, error) {
	r, err := check(b.rpcClient.DomainsIssueCertificateWithResponse(context.Background(), rpc.DomainsIssueCertificateJSONRequestBody{Hostname: host}))
	if err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty certificate response")
	}
	return base64.StdEncoding.DecodeString(r.JSON200.PfxBase64)
}

func (b *Client) RevokeCertificate(host, certID string) error {
	_, err := check(b.rpcClient.DomainsRevokeCertificateWithResponse(context.Background(), rpc.DomainsRevokeCertificateJSONRequestBody{Hostname: host, CertificateId: certID}))
	return err
}

func parseAPIError(status int, body []byte) error {
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Issues []struct {
				Path    []any  `json:"path"`
				Message string `json:"message"`
			} `json:"issues"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &payload)
	msg := payload.Message
	if len(payload.Data.Issues) > 0 {
		parts := make([]string, 0, len(payload.Data.Issues))
		for _, issue := range payload.Data.Issues {
			if len(issue.Path) > 0 {
				path := lo.Map(issue.Path, func(p any, _ int) string { return fmt.Sprint(p) })
				parts = append(parts, strings.Join(path, ".")+": "+issue.Message)
			} else {
				parts = append(parts, issue.Message)
			}
		}
		msg = strings.Join(parts, "; ")
	}
	return &APIError{Status: status, Code: payload.Code, Message: msg}
}
