package backend

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"cf-fs-desktop/internal/rpc"
)

type Client struct {
	Version         string
	rpcClient       *rpc.ClientWithResponses
	mu              sync.RWMutex
	instances       []Instance
	files           []File
	transfers       []Transfer
	transferTasks   map[string]*transferTask
	transferIndex   map[string]int
	transferSeq     uint64
	accountID       string
	accountName     string
	authenticated   bool
	epoch           uint64
	transferMu      sync.Mutex
	transferCond    *sync.Cond
	activeTransfers int
	maxTransfers    int
}

func New(c *rpc.ClientWithResponses) *Client {
	b := &Client{rpcClient: c, maxTransfers: 2}
	b.transferCond = sync.NewCond(&b.transferMu)
	return b
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Minute)
}

func (b *Client) AuthStatus() (bool, string, error) {
	b.mu.RLock()
	epoch := b.epoch
	b.mu.RUnlock()
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthStatusWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
		return false, "", err
	}
	if r.JSON200 == nil {
		return false, "", errors.New("empty auth status")
	}
	id, name := "", ""
	if r.JSON200.Account != nil {
		id, name = r.JSON200.Account.Id, r.JSON200.Account.Name
	}
	b.mu.Lock()
	if b.epoch != epoch {
		b.mu.Unlock()
		return false, "", errors.New("session changed")
	}
	b.authenticated, b.accountID, b.accountName = r.JSON200.Authenticated, id, name
	b.mu.Unlock()
	return r.JSON200.Authenticated, id, nil
}

func (b *Client) AuthAccounts() ([]Account, error) {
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

func (b *Client) AuthSelectAccount(account Account) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthSelectAccountWithResponse(c, rpc.AuthSelectAccountJSONRequestBody{Id: account.ID, Name: account.Name})
	if err := b.check(r, err); err != nil {
		return err
	}
	b.mu.Lock()
	b.accountID, b.accountName, b.authenticated = account.ID, account.Name, true
	b.epoch++
	b.instances, b.files = nil, nil
	b.mu.Unlock()
	return nil
}

func (b *Client) AuthLogin() (string, error) {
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
		_, _, err := b.AuthStatus()
		return "", err
	}
	return *r.JSON200.Url, nil
}

func (b *Client) AuthLogout() error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.AuthLogoutWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
		return err
	}
	b.mu.Lock()
	b.authenticated = false
	b.accountID = ""
	b.accountName = ""
	b.epoch++
	b.instances = nil
	b.files = nil
	b.mu.Unlock()
	return nil
}

func (b *Client) Session() (connected bool, account Account) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.authenticated, Account{ID: b.accountID, Name: b.accountName}
}

func (b *Client) Instances() []Instance {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := slices.Clone(b.instances)
	for i := range out {
		out[i].Mounts = slices.Clone(out[i].Mounts)
		out[i].Domains = slices.Clone(out[i].Domains)
		for j := range out[i].Domains {
			out[i].Domains[j].Certificates = slices.Clone(out[i].Domains[j].Certificates)
		}
	}
	return out
}

func (b *Client) InstancesList() ([]Instance, error) {
	b.mu.RLock()
	epoch := b.epoch
	b.mu.RUnlock()
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.InstancesListWithBodyWithResponse(c, "application/json", nil)
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty instances list")
	}
	b.mu.Lock()
	if b.epoch != epoch {
		b.mu.Unlock()
		return nil, errors.New("session changed")
	}
	old := b.instances
	instances := make([]Instance, 0, len(*r.JSON200))
	for _, item := range *r.JSON200 {
		inst := Instance{ID: item.Tag, Tag: item.Tag, URL: item.Url, WorkerID: item.Worker, Version: item.Version, Status: "ready", Color: "teal"}
		for _, previous := range old {
			if previous.Tag == item.Tag {
				inst.Username, inst.Password, inst.Mounts = previous.Username, previous.Password, previous.Mounts
				break
			}
		}
		for _, host := range item.CustomDomains {
			d := Domain{Hostname: host}
			for _, previous := range old {
				if previous.Tag == item.Tag {
					for _, prior := range previous.Domains {
						if prior.Hostname == host {
							d.Certificates = prior.Certificates
						}
					}
				}
			}
			inst.Domains = append(inst.Domains, d)
		}
		instances = append(instances, inst)
	}
	b.instances = instances
	b.mu.Unlock()
	return b.Instances(), nil
}

func (b *Client) Deploy(tag, user, password string) (Instance, error) {
	var old Instance
	for _, v := range b.Instances() {
		if v.ID == tag {
			old = v
			break
		}
	}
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
		return old, err
	}
	if r.JSON200 == nil {
		if old.ID == "" {
			return Instance{}, errors.New("empty deploy response")
		}
	}
	inst := old
	if old.ID != "" {
		if user != "" {
			inst.Username = user
		}
		if password != "" {
			inst.Password = password
		}
		if r.JSON200 != nil {
			inst.URL, inst.WorkerID, inst.Version = r.JSON200.Url, r.JSON200.Worker, r.JSON200.Version
		}
	} else {
		inst = Instance{ID: r.JSON200.Tag, Tag: r.JSON200.Tag, URL: r.JSON200.Url, WorkerID: r.JSON200.Worker, Version: r.JSON200.Version, Username: user, Password: password, Status: "ready", Color: "teal"}
		for _, host := range r.JSON200.CustomDomains {
			inst.Domains = append(inst.Domains, Domain{Hostname: host})
		}
	}
	b.mu.Lock()
	if old.ID != "" {
		for i := range b.instances {
			if b.instances[i].ID == tag {
				b.instances[i] = inst
				break
			}
		}
	} else {
		b.instances = append(slices.DeleteFunc(b.instances, func(v Instance) bool { return v.ID == inst.ID }), inst)
	}
	b.mu.Unlock()
	return inst, nil
}

func (b *Client) Destroy(id string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.InstancesDestroyWithResponse(c, rpc.InstancesDestroyJSONRequestBody{Tag: id})
	if err := b.check(r, err); err != nil {
		return err
	}
	b.mu.Lock()
	b.instances = slices.DeleteFunc(b.instances, func(v Instance) bool { return v.ID == id })
	b.files = slices.DeleteFunc(b.files, func(v File) bool { return v.InstanceID == id })
	b.mu.Unlock()
	return nil
}

func (b *Client) LoadMounts(tag string) ([]Mount, error) {
	b.mu.RLock()
	epoch := b.epoch
	b.mu.RUnlock()
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellFindmntWithResponse(c, rpc.ShellFindmntJSONRequestBody{Tag: tag})
	if err := b.check(r, err); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("empty mounts list")
	}
	mounts := make([]Mount, 0, len(*r.JSON200))
	for _, item := range *r.JSON200 {
		var header struct {
			Type string `json:"type"`
		}
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &header); err != nil {
			return nil, err
		}
		switch header.Type {
		case "r2":
			v, err := item.AsShellFindmnt200JSONResponseBody0()
			if err != nil {
				return nil, err
			}
			mounts = append(mounts, Mount{ID: v.Path, Path: v.Path, Kind: "R2", Bucket: v.Bucket, Name: v.Binding})
		case "s3":
			v, err := item.AsShellFindmnt200JSONResponseBody1()
			if err != nil {
				return nil, err
			}
			m := Mount{ID: v.Path, Path: v.Path, Kind: "S3", Bucket: v.Bucket, Endpoint: v.Endpoint}
			if v.Region != nil {
				m.Region = *v.Region
			}
			mounts = append(mounts, m)
		}
	}
	b.mu.Lock()
	if b.epoch != epoch {
		b.mu.Unlock()
		return nil, errors.New("session changed")
	}
	for i := range b.instances {
		if b.instances[i].ID == tag {
			b.instances[i].Mounts = mounts
		}
	}
	b.mu.Unlock()
	return mounts, nil
}

func (b *Client) AddMount(tag string, m Mount) error {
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
	if err := b.check(r, err); err != nil {
		return err
	}
	_, err = b.LoadMounts(tag)
	return err
}

func (b *Client) Unmount(tag, mountID string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.ShellUmountWithResponse(c, rpc.ShellUmountJSONRequestBody{Tag: tag, Path: mountID})
	if err := b.check(r, err); err != nil {
		return err
	}
	_, err = b.LoadMounts(tag)
	return err
}

func (b *Client) AttachDomain(tag, host string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsAttachWithResponse(c, rpc.DomainsAttachJSONRequestBody{Tag: tag, Hostname: host})
	if err := b.check(r, err); err != nil {
		return err
	}
	_, err = b.InstancesList()
	return err
}

func (b *Client) DetachDomain(host string) error {
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsDetachWithResponse(c, rpc.DomainsDetachJSONRequestBody{Hostname: host})
	if err := b.check(r, err); err != nil {
		return err
	}
	_, err = b.InstancesList()
	return err
}

func (b *Client) LoadCertificates(host string) ([]Certificate, error) {
	b.mu.RLock()
	epoch := b.epoch
	b.mu.RUnlock()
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
	b.mu.Lock()
	if b.epoch != epoch {
		b.mu.Unlock()
		return nil, errors.New("session changed")
	}
	for i := range b.instances {
		for j := range b.instances[i].Domains {
			if b.instances[i].Domains[j].Hostname == host {
				b.instances[i].Domains[j].Certificates = certs
			}
		}
	}
	b.mu.Unlock()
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
	data, err := base64.StdEncoding.DecodeString(r.JSON200.PfxBase64)
	if err != nil {
		return nil, err
	}
	_, _ = b.LoadCertificates(host)
	return data, nil
}

func (b *Client) RevokeCertificate(certID string) error {
	host := ""
	for _, inst := range b.Instances() {
		for _, d := range inst.Domains {
			for _, cert := range d.Certificates {
				if cert.ID == certID {
					host = d.Hostname
				}
			}
		}
	}
	if host == "" {
		return errors.New("certificate hostname not found")
	}
	c, cancel := ctx()
	defer cancel()
	r, err := b.rpcClient.DomainsRevokeCertificateWithResponse(c, rpc.DomainsRevokeCertificateJSONRequestBody{Hostname: host, CertificateId: certID})
	if err := b.check(r, err); err != nil {
		return err
	}
	_, err = b.LoadCertificates(host)
	return err
}

type response interface {
	StatusCode() int
	GetBody() []byte
}

func (b *Client) check(r response, err error) error {
	if err != nil {
		return err
	}
	return b.checkResponse(r.StatusCode(), r.GetBody())
}

func (b *Client) checkHTTP(r *http.Response) error {
	if r.StatusCode >= 200 && r.StatusCode < 300 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	return b.checkResponse(r.StatusCode, body)
}

func (b *Client) checkResponse(status int, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	apiErr := &APIError{Status: status}
	var payload struct {
		Defined bool   `json:"defined"`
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
	apiErr.Defined, apiErr.Code, apiErr.Message = payload.Defined, payload.Code, msg
	if errors.Is(apiErr, ErrUnauthorized) {
		b.mu.Lock()
		b.authenticated = false
		b.accountID = ""
		b.accountName = ""
		b.epoch++
		b.instances = nil
		b.files = nil
		b.mu.Unlock()
	}
	return apiErr
}
