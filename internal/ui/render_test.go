package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"cf-fs-desktop/internal/backend"
	"cf-fs-desktop/internal/rpc"

	native "github.com/egoist/mygo/ui"
)

func saveShot(t *testing.T, name string, view func()) {
	t.Helper()
	img := native.Render(view, 980, 640, 1)
	if img == nil || img.Bounds().Dx() != 980 || img.Bounds().Dy() != 640 {
		t.Fatalf("%s: unexpected image bounds %v", name, img.Bounds())
	}
	dir := os.Getenv("CF_FS_SHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestRenderViews(t *testing.T) {
	saveShot(t, "light", func() {
		a := newRenderApp(t)
		a.View()
	})
	saveShot(t, "dark", func() {
		a := newRenderApp(t)
		a.update(func(d *uiData) { d.Theme = darkTheme })
		a.View()
		native.Current().SetTheme(theme(darkTheme))
	})
	saveShot(t, "collapsed", func() {
		a := newRenderApp(t)
		a.update(func(d *uiData) { d.SidebarCollapsed = true })
		a.View()
	})
	saveShot(t, "mounts_modal", func() {
		a := newRenderApp(t)
		a.View()
		a.show("mounts")
	})
	saveShot(t, "deploy_modal", func() {
		a := newRenderApp(t)
		a.View()
		a.show("deploy")
		a.showError("Already exists: /Projects")
	})
	saveShot(t, "copy_modal", func() {
		a := newRenderApp(t)
		a.View()
		a.target = "/README.md"
		a.show("copyone")
	})
	saveShot(t, "transfers", func() {
		a := newRenderApp(t)
		b := a.client
		id := b.AddTransfer("report.pdf", "download")
		b.SetTransfer(id, "complete", 1, 1)
		b.AddTransfer("archive.zip", "upload")
		g1 := b.AddTransfer("photos/a.jpg", "upload", "grp-1")
		b.SetTransfer(g1, "complete", 1, 1)
		b.AddTransfer("photos/sub/b.jpg", "upload", "grp-1")
		a.View()
		a.pop.Set(true)
	})
	saveShot(t, "zh_light", func() {
		a := newRenderApp(t)
		a.update(func(d *uiData) { d.Lang = langZH })
		a.View()
	})
	saveShot(t, "zh_share_modal", func() {
		a := newRenderApp(t)
		a.update(func(d *uiData) { d.Lang = langZH })
		a.View()
		a.target = "/README.md"
		a.show("shareone")
	})
}

func TestI18nCompleteness(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{
		"Connected": true, "Connecting": true, "Sign in": true,
		"Name": true, "Size": true, "Modified": true, "Custom": true,
		"TAG": true, "USERNAME": true, "PASSWORD": true,
		"MOUNT PATH": true, "BUCKET NAME": true, "ENDPOINT": true, "BUCKET": true, "REGION": true,
		"WORKER URL": true, "CUSTOM DOMAIN": true,
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "i18n.go" {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "t" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			key, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			used[key] = true
			if zhMessages[key] == "" {
				t.Errorf("%s: missing zh translation for %q", name, key)
			}
			return true
		})
	}
	for key := range zhMessages {
		if !used[key] {
			t.Errorf("i18n.go: unused zh translation key %q", key)
		}
	}

	a := newRenderApp(t)
	a.update(func(d *uiData) { d.Lang = langEN })
	if got := a.t("Share"); got != "Share" {
		t.Fatalf("en translation: got %q", got)
	}
	a.toggleLang()
	if got := a.t("Share"); got != "分享" {
		t.Fatalf("zh translation: got %q", got)
	}
	if got := a.t("%d items", 3); got != "3 个项目" {
		t.Fatalf("zh format: got %q", got)
	}
}

func newRenderApp(t *testing.T) *App {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/status":
			_, _ = w.Write([]byte(`{"authenticated":true,"account":{"id":"render-account","name":"Kanata's Account"}}`))
		case "/instances/list":
			_, _ = w.Write([]byte(`[{"tag":"personal","worker":"worker-personal","url":"https://personal.example.test","customDomains":[]}]`))
		case "/shell/findmnt":
			_, _ = w.Write([]byte(`[{"type":"r2","path":"/r2","binding":"R2_BUCKET","bucket":"documents"}]`))
		case "/shell/ls":
			_, _ = w.Write([]byte(`[{"name":"Projects","kind":"dir","size":0,"modifiedTime":1700000000,"permission":0},{"name":"README.md","kind":"file","size":120,"modifiedTime":1700000000,"permission":0},{"name":"r2","kind":"dir","size":0,"modifiedTime":1700000000,"permission":0}]`))
		default:
			http.Error(w, "unexpected RPC endpoint", http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	client, err := rpc.NewClientWithResponses(server.URL, rpc.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	b := backend.New(client)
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
	return New(b)
}

func TestCurrentFilesSortAndFilter(t *testing.T) {
	files := []backend.File{
		{ID: "/.secret", InstanceID: "one", Path: "/.secret"},
		{ID: "/z", InstanceID: "one", Path: "/z", Size: 9},
		{ID: "/a", InstanceID: "one", Path: "/a", Size: 3},
		{ID: "/dir", InstanceID: "one", Path: "/dir", Dir: true},
		{ID: "/other", InstanceID: "two", Path: "/other"},
	}
	got := uiData{Files: files, SelectedInstance: "one", Path: "/", Sort: sortBySize}.CurrentFiles()
	if len(got) != 3 || got[0].ID != "/dir" || got[1].ID != "/a" || got[2].ID != "/z" {
		t.Fatalf("files: %+v", got)
	}
	if len(files) != 5 || files[0].ID != "/.secret" {
		t.Fatal("source mutated")
	}
}
