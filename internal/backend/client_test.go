package backend

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"cf-fs-desktop/internal/rpc"
)

func testBackend(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := rpc.NewClientWithResponses(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return New(client)
}

func TestShareAndEACCES(t *testing.T) {
	if got := (&Client{}).checkResponse(http.StatusForbidden, []byte(`{"defined":true,"code":"EACCES","message":""}`)).Error(); got != "Permission denied" {
		t.Fatalf("EACCES: got %q", got)
	}

	var createBody rpc.ShellShareCreateJSONRequestBody
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/shell/share/create":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = w.Write([]byte(`{"token":"signed+tok","exp":2000000000}`))
		case "/shell/share/list":
			_, _ = w.Write([]byte(`[{"paths":["/a/note.txt","/dir/sub"],"exp":2000000000}]`))
		default:
			http.NotFound(w, r)
		}
	})

	inst := Instance{ID: "demo", URL: "https://files.example.test/root/"}
	fileTarget := File{ID: "/a/note.txt", Path: "/a/note.txt"}
	dirTarget := File{ID: "/dir/sub", Path: "/dir/sub", Dir: true}

	link, err := b.Share(inst, []File{fileTarget}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	if createBody.Tag != "demo" || len(createBody.Paths) != 1 || createBody.Paths[0] != "/a/note.txt" || createBody.Ttl == nil || *createBody.Ttl != 3600 {
		t.Fatalf("unexpected share request: %+v", createBody)
	}
	u, err := url.Parse(link)
	if err != nil || u.Path != "/root/a/note.txt" || u.Query().Get("token") != "signed+tok" || !u.Query().Has("download") {
		t.Fatalf("unexpected single-file share link: %q", link)
	}

	dirLink, err := b.Share(inst, []File{dirTarget}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	uDir, err := url.Parse(dirLink)
	if err != nil || uDir.Path != "/root/dir/sub/" || uDir.Query().Get("token") != "signed+tok" || uDir.Query().Has("download") {
		t.Fatalf("unexpected single-dir share link: %q", dirLink)
	}

	multiLink, err := b.Share(inst, []File{fileTarget, dirTarget}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	uMulti, err := url.Parse(multiLink)
	if err != nil || uMulti.Path != "/root/" || uMulti.Query().Get("token") != "signed+tok" || uMulti.Query().Has("download") {
		t.Fatalf("unexpected multi share link: %q", multiLink)
	}

	shares, err := b.ListShares("demo")
	if err != nil || len(shares) != 1 || len(shares[0].Paths) != 2 || shares[0].Paths[0] != "/a/note.txt" {
		t.Fatalf("unexpected shares: %+v err=%v", shares, err)
	}
}

func TestInstanceVersionMapping(t *testing.T) {
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/instances/list":
			fmt.Fprint(w, `[{"tag":"demo","url":"https://demo.example.test","worker":"worker-demo","version":"2.10.0","customDomains":[]}]`)
		case "/instances/deploy":
			fmt.Fprint(w, `{"tag":"demo","url":"https://demo.example.test","worker":"worker-demo","version":"2.11.0","customDomains":[]}`)
		default:
			http.NotFound(w, r)
		}
	})
	instances, err := b.InstancesList()
	if err != nil || len(instances) != 1 || instances[0].Version != "2.10.0" {
		t.Fatalf("instances version mapping: instances=%+v err=%v", instances, err)
	}
	instance, err := b.Deploy("demo", "", "")
	if err != nil || instance.Version != "2.11.0" {
		t.Fatalf("deploy version mapping: instance=%+v err=%v", instance, err)
	}
}

func TestStructuredRPCErrors(t *testing.T) {
	for _, tc := range []struct {
		status  int
		code    string
		message string
	}{
		{401, "UNAUTHORIZED", "Session expired"},
		{502, "CLOUDFLARE_API_ERROR", "Cloudflare is unavailable"},
		{404, "NOT_FOUND", "Instance not found"},
		{409, "CONFLICT", "Instance already exists"},
		{412, "PRECONDITION_FAILED", "Mount is unavailable"},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"defined":true,"code":%q,"status":%d,"message":%q,"data":null}`, tc.code, tc.status, tc.message)
			})
			b.authenticated, b.accountID, b.epoch = true, "account", 7
			b.instances = []Instance{{ID: "old"}}
			b.files = []File{{ID: "old"}}
			_, err := b.InstancesList()
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected APIError, got %v", err)
			}
			if apiErr.Status != tc.status || apiErr.Code != tc.code || apiErr.Message != tc.message || !apiErr.Defined || err.Error() != tc.message {
				t.Fatalf("unexpected API error: %#v", apiErr)
			}
			if errors.Is(err, ErrUnauthorized) != (tc.status == 401) {
				t.Fatalf("unexpected unauthorized classification: %v", err)
			}
			connected, account := b.Session()
			if tc.status == 401 && (connected || account.ID != "" || b.epoch != 8 || len(b.Instances()) != 0 || len(b.Files()) != 0) {
				t.Fatal("401 did not invalidate cached authentication state")
			}
		})
	}
}

func TestAPIErrorFallback(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{404, `{"defined":true,"code":"NOT_FOUND","status":404,"message":""}`, "not found"},
		{409, `{"defined":true,"code":"","status":409,"message":""}`, "Conflict"},
		{412, `not json`, "Precondition Failed"},
	} {
		b := &Client{}
		err := b.checkResponse(tc.status, []byte(tc.body))
		if err.Error() != tc.want || strings.Contains(err.Error(), "{") {
			t.Errorf("status %d: got %q, want %q", tc.status, err, tc.want)
		}
	}
	if !errors.Is(&APIError{Status: 500, Code: "UNAUTHORIZED"}, ErrUnauthorized) {
		t.Fatal("UNAUTHORIZED code should match sentinel")
	}
}

func TestZodIssuesMessage(t *testing.T) {
	b := &Client{}
	err := b.checkResponse(http.StatusBadRequest, []byte(`{"defined":true,"code":"BAD_REQUEST","message":"Invalid request","data":{"issues":[{"path":["mount","path"],"message":"Required"},{"path":[],"message":"Try again"}]}}`))
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "mount.path: Required; Try again" || err.Error() != apiErr.Message {
		t.Fatalf("Zod issues: %v", err)
	}
}

func TestAuthLoginNullURLRefreshesStatus(t *testing.T) {
	statusCalls := 0
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/login":
			fmt.Fprint(w, `{"url":null}`)
		case "/auth/status":
			statusCalls++
			fmt.Fprint(w, `{"authenticated":true,"account":{"id":"account","name":"Account"}}`)
		default:
			http.NotFound(w, r)
		}
	})
	url, err := b.AuthLogin()
	connected, account := b.Session()
	if err != nil || url != "" || !connected || account.ID != "account" || statusCalls != 1 {
		t.Fatalf("login: url=%q err=%v connected=%v account=%q status calls=%d", url, err, connected, account.ID, statusCalls)
	}
}

func TestDownloadErrorInvalidatesAuth(t *testing.T) {
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"defined":true,"code":"UNAUTHORIZED","status":401,"message":"Sign in again","data":null}`)
	})
	b.authenticated = true
	b.accountID = "account"
	id := b.AddTransfer("file", "download")
	err := b.DownloadFile(id, "tag", "/file", t.TempDir()+"/file", 0, nil)
	connected, _ := b.Session()
	if !errors.Is(err, ErrUnauthorized) || connected {
		t.Fatalf("download error did not invalidate auth: %v", err)
	}
}

type rpcFixture struct {
	mu      sync.Mutex
	tags    []string
	files   map[string]map[string]bool
	mounts  map[string]map[string]map[string]any
	domains map[string][]string
	certs   map[string][]string
}

func newRPCClient(t *testing.T) *Client {
	t.Helper()
	f := &rpcFixture{
		tags:    []string{"personal"},
		files:   map[string]map[string]bool{"personal": {"/Projects": true, "/README.md": false, "/notes.txt": false, "/r2": true}},
		mounts:  map[string]map[string]map[string]any{"personal": {"/r2": {"type": "r2", "path": "/r2", "binding": "R2_BUCKET", "bucket": "documents"}}},
		domains: map[string][]string{}, certs: map[string][]string{},
	}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	client, err := rpc.NewClientWithResponses(server.URL, rpc.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	b := New(client)
	if _, _, err := b.AuthStatus(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.InstancesList(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.LoadMounts("personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ListDir("personal", "/"); err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *rpcFixture) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = map[string]any{}
	}
	str := func(key string) string { value, _ := body[key].(string); return value }
	tag, filePath, host := str("tag"), str("path"), str("hostname")
	f.mu.Lock()
	defer f.mu.Unlock()
	var result any = map[string]any{}
	switch r.URL.Path {
	case "/auth/status":
		result = map[string]any{"authenticated": true, "account": map[string]any{"id": "test-account", "name": "Test Account"}}
	case "/instances/list":
		items := make([]any, 0, len(f.tags))
		for _, name := range f.tags {
			items = append(items, map[string]any{"tag": name, "worker": "worker-" + name, "url": "https://" + name + ".example.test", "customDomains": f.domains[name]})
		}
		result = items
	case "/instances/deploy":
		if !slices.Contains(f.tags, tag) {
			f.tags = append(f.tags, tag)
			f.files[tag] = map[string]bool{}
			f.mounts[tag] = map[string]map[string]any{}
		}
		result = map[string]any{"tag": tag, "worker": "worker-" + tag, "url": "https://" + tag + ".example.test", "customDomains": f.domains[tag]}
	case "/instances/destroy":
		f.tags = slices.DeleteFunc(f.tags, func(v string) bool { return v == tag })
		delete(f.files, tag)
		delete(f.mounts, tag)
	case "/shell/ls":
		if f.files[tag] == nil {
			http.Error(w, "instance missing", http.StatusNotFound)
			return
		}
		if filePath != "/" && !f.files[tag][filePath] {
			http.Error(w, "directory missing", http.StatusNotFound)
			return
		}
		paths := make([]string, 0)
		for p := range f.files[tag] {
			if path.Dir(p) == filePath {
				paths = append(paths, p)
			}
		}
		sort.Strings(paths)
		items := make([]any, 0, len(paths))
		for _, p := range paths {
			kind := "file"
			if f.files[tag][p] {
				kind = "dir"
			}
			items = append(items, map[string]any{"name": path.Base(p), "kind": kind, "size": 12, "modifiedTime": 1700000000, "permission": 0})
		}
		result = items
	case "/shell/mkdir":
		if _, exists := f.files[tag][filePath]; exists {
			http.Error(w, "already exists", http.StatusConflict)
			return
		}
		f.files[tag][filePath] = true
	case "/shell/mv":
		from, to := str("from"), str("to")
		isDir, exists := f.files[tag][from]
		if !exists || strings.HasPrefix(to, from+"/") {
			http.Error(w, "invalid move", http.StatusBadRequest)
			return
		}
		if _, exists := f.files[tag][to]; exists {
			http.Error(w, "already exists", http.StatusConflict)
			return
		}
		if parent := path.Dir(to); parent != "/" && !f.files[tag][parent] {
			http.Error(w, "destination missing", http.StatusNotFound)
			return
		}
		delete(f.files[tag], from)
		f.files[tag][to] = isDir
		if isDir {
			for p, dir := range f.files[tag] {
				if strings.HasPrefix(p, from+"/") {
					delete(f.files[tag], p)
					f.files[tag][to+strings.TrimPrefix(p, from)] = dir
				}
			}
		}
	case "/shell/rm":
		delete(f.files[tag], filePath)
		for p := range f.files[tag] {
			if strings.HasPrefix(p, filePath+"/") {
				delete(f.files[tag], p)
			}
		}
	case "/shell/findmnt":
		items := make([]any, 0, len(f.mounts[tag]))
		for _, m := range f.mounts[tag] {
			items = append(items, m)
		}
		result = items
	case "/shell/mount":
		if f.mounts[tag][filePath] != nil {
			http.Error(w, "already mounted", http.StatusConflict)
			return
		}
		m := map[string]any{"type": str("type"), "path": filePath, "bucket": str("bucket")}
		if str("type") == "r2" {
			m["binding"], m["bucket"] = "R2_BUCKET", str("name")
		} else {
			m["endpoint"] = str("endpoint")
			if body["region"] != nil {
				m["region"] = body["region"]
			}
		}
		f.mounts[tag][filePath] = m
		f.files[tag][filePath] = true
		result = m
	case "/shell/umount":
		delete(f.mounts[tag], filePath)
	case "/domains/attach":
		f.domains[tag] = append(f.domains[tag], host)
		result = map[string]any{"url": "https://" + host}
	case "/domains/detach":
		for key, domains := range f.domains {
			f.domains[key] = slices.DeleteFunc(domains, func(v string) bool { return v == host })
		}
	case "/domains/issueCertificate":
		f.certs[host] = append(f.certs[host], "cert-1")
		result = map[string]any{"certificateId": "cert-1", "pfxBase64": base64.StdEncoding.EncodeToString([]byte("pfx"))}
	case "/domains/listCertificates":
		items := make([]any, 0, len(f.certs[host]))
		for _, id := range f.certs[host] {
			items = append(items, map[string]any{"id": id, "expiresOn": "2027-01-01"})
		}
		result = items
	case "/domains/revokeCertificate":
		f.certs[host] = slices.DeleteFunc(f.certs[host], func(v string) bool { return v == str("certificateId") })
	default:
		http.Error(w, "unknown endpoint", http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func TestFilesThroughRPC(t *testing.T) {
	b := newRPCClient(t)
	if len(b.Files()) != 4 {
		t.Fatal("root listing not loaded")
	}
	if !b.HasDir("personal", CleanPath("/Projects")) {
		t.Fatal("loaded directory missing")
	}
	if _, err := b.ListDir("personal", "/Projects"); err != nil {
		t.Fatal(err)
	}
	if err := b.NewFolder("personal", "/Projects", "drafts"); err != nil {
		t.Fatal(err)
	}
	if err := b.Rename("/Projects/drafts", "final"); err != nil {
		t.Fatal(err)
	}
	if !b.HasDir("personal", "/Projects/final") {
		t.Fatal("renamed folder missing")
	}
	if b.HasDir("personal", "/missing") {
		t.Fatal("missing folder accepted")
	}
	if err := b.Move("personal", []string{"/Projects/final"}, "/"); err != nil {
		t.Fatal(err)
	}
	if !b.HasDir("personal", "/final") {
		t.Fatal("moved folder missing")
	}
	if err := b.Delete("personal", []string{"/final"}); err != nil {
		t.Fatal(err)
	}
	if b.HasDir("personal", "/final") {
		t.Fatal("deleted folder remains")
	}
}

func TestInstancesMountsAndDomainsThroughRPC(t *testing.T) {
	b := newRPCClient(t)
	inst, err := b.Deploy("team", "sam", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Tag != "team" || inst.ID != "team" || inst.URL == "" {
		t.Fatalf("deployment: %+v", inst)
	}
	if _, err := b.Deploy(inst.ID, "new", ""); err != nil {
		t.Fatal(err)
	}
	if err := b.AddMount(inst.ID, Mount{Path: "/archive", Kind: "R2", Name: "archive"}); err != nil {
		t.Fatal(err)
	}
	inst = b.Instances()[1]
	if len(inst.Mounts) != 1 {
		t.Fatal("mount missing")
	}
	if err := b.Unmount(inst.ID, inst.Mounts[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := b.AttachDomain(inst.ID, "files.example.com"); err != nil {
		t.Fatal(err)
	}
	data, err := b.IssueCertificate("files.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pfx" {
		t.Fatal("PFX was not decoded")
	}
	inst = b.Instances()[1]
	if len(inst.Domains) != 1 || len(inst.Domains[0].Certificates) != 1 {
		t.Fatal("certificate missing")
	}
	if err := b.RevokeCertificate(inst.Domains[0].Certificates[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := b.DetachDomain("files.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := b.Destroy(inst.ID); err != nil {
		t.Fatal(err)
	}
	if remaining := b.Instances(); len(remaining) != 1 || remaining[0].ID != "personal" {
		t.Fatal("destroy did not retain remaining instance")
	}
}

func TestFilesTransfersAndSnapshotIsolation(t *testing.T) {
	b := newRPCClient(t)
	files := b.Files()
	if len(files) != 4 {
		t.Fatalf("files: %+v", files)
	}
	id := b.AddTransfer("photo.png", "upload")
	b.SetTransfer(id, "complete", 1, 1)
	if b.Transfers()[0].Progress != 100 {
		t.Fatal("transfer progress missing")
	}
	b.ClearTransfers()
	if len(b.Transfers()) != 0 {
		t.Fatal("completed transfer remains")
	}
	g1 := b.AddTransfer("photos/a.jpg", "upload", "grp-1")
	g2 := b.AddTransfer("photos/sub/b.jpg", "upload", "grp-1")
	b.SetTransfer(g1, "complete", 1, 1)
	b.ClearTransfers()
	if len(b.Transfers()) != 2 {
		t.Fatalf("active group should not be partially cleared, got %d", len(b.Transfers()))
	}
	b.CancelTransfer(g2)
	if b.TransferStatus(g2) != "cancelled" {
		t.Fatalf("expected g2 cancelled, got %q", b.TransferStatus(g2))
	}
	b.ClearTransfers()
	if len(b.Transfers()) != 0 {
		t.Fatalf("finished group should clear, got %d", len(b.Transfers()))
	}
	instances := b.Instances()
	instances[0].Mounts = nil
	files = nil
	if len(b.Instances()[0].Mounts) == 0 || len(b.Files()) == 0 {
		t.Fatal("snapshot aliases backend cache")
	}
}

func TestDeployUpdatesInPlace(t *testing.T) {
	b := testBackend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"tag":"team","worker":"new-worker","url":"https://team.example.test","customDomains":[]}`)
	})
	b.instances = []Instance{
		{ID: "personal", Tag: "personal"},
		{ID: "team", Tag: "team", Username: "sam", Password: "pw", Mounts: []Mount{{ID: "/archive"}}, Domains: []Domain{{Hostname: "files.example.com"}}},
	}
	inst, err := b.Deploy("team", "", "")
	if err != nil {
		t.Fatal(err)
	}
	instances := b.Instances()
	if len(instances) != 2 || instances[0].ID != "personal" || instances[1].ID != "team" || inst.Username != "sam" || inst.Password != "pw" || len(inst.Mounts) != 1 || len(inst.Domains) != 1 || inst.WorkerID != "new-worker" {
		t.Fatalf("updated instance: %+v; all: %+v", inst, instances)
	}
}
