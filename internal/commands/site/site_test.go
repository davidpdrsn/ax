package site

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseName(t *testing.T) {
	for _, ok := range []string{"a", "ai-review", "games2", strings.Repeat("a", 63)} {
		if _, err := parseName(ok); err != nil {
			t.Errorf("parseName(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-a", "a-", "AI", "a.b", "a_b", "svc:a", strings.Repeat("a", 64)} {
		if _, err := parseName(bad); err == nil {
			t.Errorf("parseName(%q) succeeded", bad)
		}
	}
}

func svc(name, machine, port, serves string) service {
	return service{
		Name: "svc:" + name,
		Tags: []string{siteTag},
		Annotations: map[string]string{
			annotationMachine: machine,
			annotationPort:    port,
			annotationServes:  serves,
		},
	}
}

func TestPickPort(t *testing.T) {
	allFree := func(int) bool { return true }
	services := []service{
		svc("a", "butbox", "8500", "files /a"),
		svc("b", "hetzner-1", "8501", "files /b"),
		svc("games", "butbox", "8417", "port"),
	}
	taken := takenPorts(services, "butbox")

	if got := pickPort(service{}, false, taken, allFree); got != 8501 {
		t.Errorf("new site: port %d, want 8501, the first one no site on butbox has", got)
	}
	if got := pickPort(services[0], true, taken, allFree); got != 8500 {
		t.Errorf("republished site: port %d, want its old 8500", got)
	}
	if got := pickPort(services[2], true, taken, allFree); got != 8501 {
		t.Errorf("port site turned into files: port %d, want 8501 from the range", got)
	}
	if got := pickPort(service{}, false, taken, func(p int) bool { return p > 8600 }); got != 8601 {
		t.Errorf("busy ports: port %d, want 8601", got)
	}
	if got := pickPort(service{}, false, taken, func(int) bool { return false }); got != 0 {
		t.Errorf("no free port: port %d, want 0", got)
	}
}

func TestUnitFile(t *testing.T) {
	files := Files{Dir: "/home/me/100% $site"}
	unit := unitFile("ai-review", files, files.process(8500, "/run/current-system/sw/bin/ax"))
	want := `ExecStart="/run/current-system/sw/bin/ax" "site" "serve-files" "--port" "8500" "/home/me/100%% $$site"`
	if !strings.Contains(unit, want+"\n") {
		t.Errorf("unit has no line\n%s\n%s", want, unit)
	}

	command := Command{Line: `./app/bin/games --name "$USER"`, Dir: "/home/me/games", Path: "/bin:/usr/bin", Shell: "/bin/sh"}
	unit = unitFile("games", command, command.process(8501, "ax"))
	for _, want := range []string{
		`ExecStart="/bin/sh" "-c" "./app/bin/games --name \"$$USER\""`,
		`WorkingDirectory=/home/me/games`,
		`Environment="PORT=8501"`,
		`Environment="PATH=/bin:/usr/bin"`,
	} {
		if !strings.Contains(unit, want+"\n") {
			t.Errorf("unit has no line\n%s\n%s", want, unit)
		}
	}
}

func TestSitesOf(t *testing.T) {
	services := []service{
		svc("ai-review", "butbox", "8500", "files /x"),
		{Name: "svc:legacy", Tags: []string{siteTag}},
		{Name: "svc:other", Tags: []string{"tag:other"}},
	}
	sites := sitesOf(services, "tail.ts.net")
	if len(sites) != 2 {
		t.Fatalf("got %d sites, want 2: %+v", len(sites), sites)
	}
	want := Site{Name: "ai-review", URL: "https://ai-review.tail.ts.net", Machine: "butbox", Port: 8500, Serves: "files /x"}
	if sites[0] != want {
		t.Errorf("got %+v, want %+v", sites[0], want)
	}
	if sites[1] != (Site{Name: "legacy", URL: "https://legacy.tail.ts.net"}) {
		t.Errorf("legacy service: got %+v", sites[1])
	}
}

func TestDirectoryPage(t *testing.T) {
	sites := sitesOf([]service{
		svc("games", "butbox", "8417", "port"),
		svc("sites", "butbox", "8501", "directory"),
		svc("stonks", "hetzner-1", "7418", "port"),
		svc("x<y", "butbox", "8500", "port"),
	}, "tail.ts.net")
	var page bytes.Buffer
	if err := directoryPage(&page, sites, "tail.ts.net"); err != nil {
		t.Fatal(err)
	}
	html := page.String()
	for _, want := range []string{
		`<a href="https://games.tail.ts.net">games</a>`,
		`data-machine="hetzner-1" aria-pressed="false">hetzner-1</button>`,
		`3 sites`,
		`x&lt;y`,
		`<link rel="apple-touch-icon" href="/apple-touch-icon.png">`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("page has no %q", want)
		}
	}
	if strings.Contains(html, "https://sites.tail.ts.net") {
		t.Error("page lists the directory itself")
	}
}

func TestDirectoryHandlerServesIcon(t *testing.T) {
	rec := httptest.NewRecorder()
	directoryHandler(nil, "tail.ts.net").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/apple-touch-icon.png", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), touchIcon) {
		t.Errorf("GET /apple-touch-icon.png: %d %q, want the icon as image/png", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestFilesHandlerHidesDotPaths(t *testing.T) {
	dir := t.TempDir()
	for path, body := range map[string]string{"index.html": "page", ".git/HEAD": "ref", "a/.env": "secret"} {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	handler := filesHandler(dir)
	for path, want := range map[string]int{"/": 200, "/index.html": 301, "/.git/HEAD": 404, "/.git/": 404, "/a/.env": 404} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s: %d, want %d", path, rec.Code, want)
		}
	}
}
