package backend

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"cf-fs-desktop/internal/rpc"
)

type Client struct {
	Version   string
	rpcClient *rpc.ClientWithResponses
}

func New(c *rpc.ClientWithResponses) *Client {
	return &Client{rpcClient: c}
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Minute)
}

func (b *Client) AuthStatus() (bool, Account, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthStatusWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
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
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthAccountsWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty accounts response")
	}
	accounts := make([]Account, len(*r.JSON200))
	for i, account := range *r.JSON200 {
		accounts[i] = Account{ID: account.Id, Name: account.Name}
	}
	return accounts, nil
}

func (b *Client) SelectAccount(account Account) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthSelectAccountWithResponse(c, rpc.AuthSelectAccountJSONRequestBody{Id: account.ID, Name: account.Name})
	return b.check(r, err)
}

func (b *Client) Login() (string, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthLoginWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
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
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthLogoutWithBodyWithResponse(c, "application/json", nil)
	return b.check(r, err)
}

func (b *Client) ListInstances() ([]Instance, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.InstancesListWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty instances list")
	}
	instances := make([]Instance, 0, len(*r.JSON200))
	for _, item := range *r.JSON200 {
		inst := Instance{Tag: item.Tag, URL: item.Url, WorkerID: item.Worker, Version: item.Version}
		for _, host := range item.CustomDomains {
			inst.Domains = append(inst.Domains, Domain{Hostname: host})
		}
		instances = append(instances, inst)
	}
	return instances, nil
}

func (b *Client) Deploy(tag, user, password string) (Instance, error) {
	c, cancel := ctx()
	defer cancel()
	body := rpc.InstancesDeployJSONRequestBody{Tag: tag}
	if user != "" && password != "" {
		body.BasicAuth = &struct {
			Password string `json:"password"`
			Username string `json:"username"`
		}{Username: user, Password: password}
	}
	r, err := b.rpcClient.InstancesDeployWithResponse(c, body)
	if err := b.check(r, err); err != nil {
		return Instance{}, err
	}
	if r.JSON200 == nil {
		return Instance{}, errors.New("empty deploy response")
	}
	inst := Instance{
		Tag: r.JSON200.Tag, URL: r.JSON200.Url,
		WorkerID: r.JSON200.Worker, Version: r.JSON200.Version,
		Username: user,
	}
	for _, host := range r.JSON200.CustomDomains {
		inst.Domains = append(inst.Domains, Domain{Hostname: host})
	}
	return inst, nil
}

func (b *Client) Destroy(id string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.InstancesDestroyWithResponse(c, rpc.InstancesDestroyJSONRequestBody{Tag: id})
	return b.check(r, err)
}

func (b *Client) ListMounts(tag string) ([]Mount, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellFindmntWithResponse(c, rpc.ShellFindmntJSONRequestBody{Tag: tag})
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	var raw []struct {
		Type, Path, Bucket, Binding, Endpoint, Region string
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
		}
	}
	return mounts, nil
}

func (b *Client) Mount(tag string, m Mount) error {
	var body rpc.ShellMountJSONBody
	if strings.EqualFold(m.Kind, "R2") {
		var name *string
		if n := strings.TrimSpace(m.Name); n != "" {
			name = &n
		}
		if err := body.FromShellMountJSONBody0(rpc.ShellMountJSONBody0{Tag: tag, Path: m.Path, Type: "r2", Name: name}); err != nil {
			return err
		}
	} else {
		var region *string
		if m.Region != "" {
			region = &m.Region
		}
		if err := body.FromShellMountJSONBody1(rpc.ShellMountJSONBody1{Tag: tag, Path: m.Path, Type: "s3", Bucket: m.Bucket, Endpoint: m.Endpoint, AccessKeyId: m.AccessKeyID, AccessKeySecret: m.AccessKeySecret, Region: region}); err != nil {
			return err
		}
	}
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellMountWithResponse(c, rpc.ShellMountJSONRequestBody(body))
	return b.check(r, err)
}

func (b *Client) Unmount(tag, mountPath string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellUmountWithResponse(c, rpc.ShellUmountJSONRequestBody{Tag: tag, Path: mountPath})
	return b.check(r, err)
}

func (b *Client) AttachDomain(tag, host string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsAttachWithResponse(c, rpc.DomainsAttachJSONRequestBody{Tag: tag, Hostname: host})
	return b.check(r, err)
}

func (b *Client) DetachDomain(host string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsDetachWithResponse(c, rpc.DomainsDetachJSONRequestBody{Hostname: host})
	return b.check(r, err)
}

func (b *Client) ListCertificates(host string) ([]Certificate, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsListCertificatesWithResponse(c, rpc.DomainsListCertificatesJSONRequestBody{Hostname: host})
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty certificates list")
	}
	certs := make([]Certificate, 0, len(*r.JSON200))
	for _, v := range *r.JSON200 {
		certs = append(certs, Certificate{ID: v.Id, ExpiresOn: v.ExpiresOn})
	}
	return certs, nil
}

func (b *Client) IssueCertificate(host string) ([]byte, error) {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsIssueCertificateWithResponse(c, rpc.DomainsIssueCertificateJSONRequestBody{Hostname: host})
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty certificate response")
	}
	return base64.StdEncoding.DecodeString(r.JSON200.PfxBase64)
}

func (b *Client) RevokeCertificate(host, certID string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsRevokeCertificateWithResponse(c, rpc.DomainsRevokeCertificateJSONRequestBody{Hostname: host, CertificateId: certID})
	return b.check(r, err)
}

type response interface {
	StatusCode() int
	GetBody() []byte
}

func (b *Client) check(r response, err error) error {
	if err != nil {
		return err
	}
	return checkResponse(r.StatusCode(), r.GetBody())
}

func checkResponse(status int, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	apiErr := &APIError{Status: status}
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
				path := make([]string, len(issue.Path))
				for i, p := range issue.Path {
					path[i] = fmt.Sprint(p)
				}
				parts = append(parts, strings.Join(path, ".")+": "+issue.Message)
			} else {
				parts = append(parts, issue.Message)
			}
		}
		msg = strings.Join(parts, "; ")
	}
	apiErr.Code, apiErr.Message = payload.Code, msg
	return apiErr
}
