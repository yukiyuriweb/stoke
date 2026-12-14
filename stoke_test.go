package main

import (
	"errors"
	tea "github.com/charmbracelet/bubbletea"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseEnvLine(t *testing.T) {
	cases := []struct {
		line, key, value string
		ok               bool
	}{
		{"DB_CONNECTION=mysql", "DB_CONNECTION", "mysql", true},
		{"export APP_NAME=\"My App\"", "APP_NAME", "My App", true},
		{"MAIL_FROM='a # b'", "MAIL_FROM", "a # b", true},
		{"QUEUE_CONNECTION=redis # comment", "QUEUE_CONNECTION", "redis", true},
		{"# DB_HOST=x", "", "", false},
		{"", "", "", false},
		{"NOEQUALS", "", "", false},
	}
	for _, c := range cases {
		key, value, ok := parseEnvLine(c.line)
		if key != c.key || value != c.value || ok != c.ok {
			t.Errorf("parseEnvLine(%q) = %q, %q, %v", c.line, key, value, ok)
		}
	}
}

func TestFindProjectRootWalksUp(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "artisan"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "app", "Models")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindProjectRoot(sub)
	if err != nil || got != root {
		t.Fatalf("got %q, %v; want %q", got, err, root)
	}
	if _, err := FindProjectRoot(t.TempDir()); err == nil {
		t.Fatal("expected an error outside a Laravel project")
	}
}

func TestNeededServiceFamilies(t *testing.T) {
	env := map[string]string{
		"DB_CONNECTION":    "mysql",
		"DB_HOST":          "127.0.0.1",
		"QUEUE_CONNECTION": "redis",
		"CACHE_STORE":      "redis",
		"MAIL_HOST":        "localhost",
		"MAIL_PORT":        "1025",
	}
	got := NeededServiceFamilies(env)
	want := []string{"mysql", "redis", "mailpit"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	remote := NeededServiceFamilies(map[string]string{
		"DB_CONNECTION": "pgsql", "DB_HOST": "db.example.com",
	})
	if len(remote) != 0 {
		t.Fatalf("remote database should need no local service, got %v", remote)
	}
	if got := NeededServiceFamilies(map[string]string{"DB_CONNECTION": "sqlite"}); len(got) != 0 {
		t.Fatalf("sqlite should need no service, got %v", got)
	}
}

func TestResolveFormula(t *testing.T) {
	services := []BrewService{
		{Name: "mysql@8.0"}, {Name: "mysql@8.4"}, {Name: "postgresql@17"},
		{Name: "postgresql@18", Running: true}, {Name: "valkey"},
	}
	cases := []struct {
		family string
		cfg    Config
		want   string
		ok     bool
	}{
		{"mysql", Config{}, "mysql@8.4", true},
		{"mysql", Config{Formulas: map[string]string{"mysql": "mysql@8.0"}}, "mysql@8.0", true},
		{"postgresql", Config{}, "postgresql@18", true},
		{"redis", Config{}, "valkey", true},
		{"mariadb", Config{}, "", false},
	}
	for _, c := range cases {
		got, ok := ResolveFormula(c.family, c.cfg, services)
		if got != c.want || ok != c.ok {
			t.Errorf("ResolveFormula(%q) = %q, %v; want %q, %v", c.family, got, ok, c.want, c.ok)
		}
	}
	unversioned := []BrewService{{Name: "mysql@8.4"}, {Name: "mysql"}}
	if got, _ := ResolveFormula("mysql", Config{}, unversioned); got != "mysql" {
		t.Errorf("unversioned formula should win, got %q", got)
	}
}

func TestDefaultProcSpecs(t *testing.T) {
	p := &Project{
		Env:            map[string]string{"QUEUE_CONNECTION": "sync"},
		Packages:       map[string]bool{"laravel/pail": true},
		PackageManager: "pnpm",
		HasDevScript:   true,
	}
	specs := DefaultProcSpecs(p)
	byName := map[string]ProcSpec{}
	for _, s := range specs {
		byName[s.Name] = s
	}
	if byName["queue"].Autostart {
		t.Error("queue should not autostart with the sync driver")
	}
	if byName["vite"].Command != "pnpm run dev" || !byName["vite"].Autostart {
		t.Errorf("unexpected vite spec %+v", byName["vite"])
	}
	if _, ok := byName["pail"]; !ok {
		t.Error("pail should be offered when installed")
	}
	if _, ok := byName["horizon"]; ok {
		t.Error("horizon should not be offered when not installed")
	}

	p.Packages["laravel/horizon"] = true
	p.Env["QUEUE_CONNECTION"] = "redis"
	specs = DefaultProcSpecs(p)
	if specs[0].Name != "horizon" {
		t.Errorf("horizon should replace queue:listen, got %q", specs[0].Name)
	}
}

func TestApplyConfig(t *testing.T) {
	specs := []ProcSpec{{"queue", "a", true}, {"pail", "b", false}}
	cfg := Config{
		Disable:   []string{"pail"},
		Processes: []ProcSpec{{"queue", "c", false}, {"ssr", "d", true}},
	}
	got := ApplyConfig(specs, cfg)
	want := []ProcSpec{{"queue", "c", false}, {"ssr", "d", true}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLoadConfigProjectOverridesFormula(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	data := `{"formulas": {"mysql": "mysql@8.0"}, "services": ["mailpit"]}`
	if err := os.WriteFile(filepath.Join(dir, ".stoke.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Formulas["mysql"] != "mysql@8.0" || !slices.Equal(cfg.Services, []string{"mailpit"}) {
		t.Fatalf("unexpected config %+v", cfg)
	}
	if err := os.WriteFile(filepath.Join(dir, ".stoke.json"), []byte("{"), 0o644); err == nil {
		if _, err := LoadConfig(dir); err == nil {
			t.Fatal("expected an error for invalid JSON")
		}
	}
}

func TestLogBuffer(t *testing.T) {
	b := NewLogBuffer(4)
	_, _ = b.Write([]byte("one\ntw"))
	_, _ = b.Write([]byte("o\nprogress 10%\rprogress 100%\n"))
	if got := b.String(); got != "one\ntwo\nprogress 100%" {
		t.Fatalf("got %q", got)
	}
	for i := 0; i < 10; i++ {
		b.Println("x")
	}
	if n := len(strings.Split(b.String(), "\n")); n > 5 {
		t.Fatalf("buffer kept %d lines, limit is 4 (+25%%)", n)
	}
}

func TestProcessTableTreeRSS(t *testing.T) {
	table := ParseProcessTable([]byte("  10 1 100\n  11 10 50\n  12 11 25\n  20 1 999\n"))
	if got, ok := table.TreeRSS(10); !ok || got != 175 {
		t.Fatalf("got %d, %v; want 175", got, ok)
	}
	if _, ok := table.TreeRSS(42); ok {
		t.Fatal("missing pid should not be found")
	}
}

func TestProcStartStop(t *testing.T) {
	p := NewProc(ProcSpec{Name: "sleep", Command: "echo hello; sleep 30"}, t.TempDir())
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(p.Log.String(), "hello") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if !p.Running() || !strings.Contains(p.Log.String(), "hello") {
		t.Fatalf("process did not run: %q", p.Log.String())
	}
	started := time.Now()
	p.Stop()
	if p.Running() {
		t.Fatal("process still running after Stop")
	}
	if time.Since(started) > 3*time.Second {
		t.Fatal("Stop should not need SIGKILL for sleep")
	}
}

func TestStoppedServicesStayListed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := &Project{Name: "app", Env: map[string]string{"DB_CONNECTION": "mysql"}}
	m := newModel(p, Config{}, nil, false)
	m.applyBrew(brewMsg{services: []BrewService{
		{Name: "mysql@8.4"},
		{Name: "httpd"},
		{Name: "php", Running: true},
	}})
	var names []string
	for _, it := range m.services {
		names = append(names, it.svc.Formula)
	}
	want := []string{"mysql@8.4", "httpd", "php"}
	if !slices.Equal(names, want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	if !m.services[0].svc.Needed || m.services[1].svc.Needed {
		t.Fatal("only the project's services should be marked needed")
	}
}

func TestStopArgsUnloadWithoutUnregistering(t *testing.T) {
	registered := BrewService{Name: "php", ServiceName: "sh.brew.php", Registered: true}
	want := []string{"launchctl", "bootout", "gui/501/sh.brew.php"}
	if got := stopArgs(registered, 501); !slices.Equal(got, want) {
		t.Errorf("registered: got %v, want %v", got, want)
	}
	ran := BrewService{Name: "mysql@8.4", ServiceName: "sh.brew.mysql@8.4"}
	want = []string{"launchctl", "bootout", "gui/501/sh.brew.mysql@8.4"}
	if got := stopArgs(ran, 501); !slices.Equal(got, want) {
		t.Errorf("unregistered: got %v, want %v", got, want)
	}
}

func TestStartArgsKeepLoginRegistration(t *testing.T) {
	cases := []struct {
		name string
		info BrewService
		want []string
	}{
		{"not loaded, not registered", BrewService{Name: "mysql@8.4"},
			[]string{"brew", "services", "run", "mysql@8.4"}},
		{"loaded but stopped by kill", BrewService{
			Name: "httpd", ServiceName: "homebrew.mxcl.httpd", Loaded: true, Registered: true,
		}, []string{"launchctl", "kickstart", "gui/501/homebrew.mxcl.httpd"}},
		{"registered, not loaded", BrewService{Name: "php", Registered: true},
			[]string{"brew", "services", "start", "php"}},
	}
	for _, c := range cases {
		if got := startArgs(c.info, 501); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEmptyLogNeedsConfirmation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	logPath := filepath.Join(t.TempDir(), "php-fpm.log")
	if err := os.WriteFile(logPath, []byte("old error\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newModel(&Project{Env: map[string]string{}}, Config{}, nil, false)
	m.applyBrew(brewMsg{services: []BrewService{{Name: "php", ErrorLogPath: logPath}}})
	pressD := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")}

	m.handleKey(pressD)
	if info, _ := os.Stat(logPath); info.Size() == 0 {
		t.Fatal("the first D should only ask for confirmation")
	}
	m.handleKey(pressD)
	info, err := os.Stat(logPath)
	if err != nil || info.Size() != 0 {
		t.Fatalf("the second D should empty the file, not remove it: %v", err)
	}

	m.handleKey(pressD)
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if m.status != "" {
		t.Fatalf("cancelling should clear the prompt, got %q", m.status)
	}
	m.handleKey(pressD)
	if !strings.Contains(m.status, "again") {
		t.Fatal("another key in between should cancel the confirmation")
	}
}

func TestEmptyLogClearsEveryServiceSharingTheFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	logPath := filepath.Join(t.TempDir(), "php-fpm.log")
	if err := os.WriteFile(logPath, []byte("old error\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newModel(&Project{Env: map[string]string{}}, Config{}, nil, false)
	m.applyBrew(brewMsg{services: []BrewService{
		{Name: "php", ErrorLogPath: logPath},
		{Name: "php@8.5", ErrorLogPath: logPath},
	}})
	for _, it := range m.services {
		it.svc.Log.Println("old error")
	}
	pressD := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")}
	m.cursor = 1 // php@8.5
	m.handleKey(pressD)
	m.handleKey(pressD)
	for _, it := range m.services {
		if strings.Contains(it.svc.Log.String(), "old error") {
			t.Errorf("%s still shows the emptied log", it.svc.Formula)
		}
	}
}

func TestStopBrewServiceRejectsMissingLabel(t *testing.T) {
	if _, err := StopBrewService(BrewService{Name: "mysql"}); err == nil {
		t.Fatal("stopping without a launchd label should fail before running launchctl")
	}
}

func TestBrewRefreshDoesNotStackTimers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newModel(&Project{Env: map[string]string{}}, Config{}, nil, false)
	m.applyBrew(brewMsg{services: []BrewService{{Name: "php"}}})
	if cmd := m.applyBrew(brewMsg{services: []BrewService{{Name: "php"}}}); cmd != nil {
		t.Fatal("a brew refresh after start/stop must not schedule another timer")
	}
}

func TestStartErrorStaysVisible(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newModel(&Project{Env: map[string]string{}}, Config{}, nil, false)
	m.applyBrew(brewMsg{services: []BrewService{{Name: "mysql@8.4"}}})
	m.services[0].svc.Busy = "starting"
	m.pendingProcs = true
	m.applySvcDone(svcDoneMsg{formula: "mysql@8.4", start: true, err: errors.New("boom")})
	if !strings.Contains(m.status, "boom") {
		t.Fatalf("start error should stay in the footer, got %q", m.status)
	}
}

func TestEmptyLogFilesSkipsMissingFile(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "err.log")
	if err := os.WriteFile(existing, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewService("svc", false)
	svc.Info = BrewService{LogPath: filepath.Join(dir, "missing.log"), ErrorLogPath: existing}
	if err := svc.EmptyLogFiles(); err != nil {
		t.Fatalf("a missing log file should be skipped: %v", err)
	}
	if info, _ := os.Stat(existing); info.Size() != 0 {
		t.Fatal("the existing log file should be emptied")
	}
}

func TestLegacyAndCurrentEnvKeysTogether(t *testing.T) {
	env := map[string]string{
		"CACHE_STORE": "memcached", "CACHE_DRIVER": "file", "MEMCACHED_HOST": "127.0.0.1",
	}
	if got := NeededServiceFamilies(env); !slices.Equal(got, []string{"memcached"}) {
		t.Errorf("CACHE_STORE should win over CACHE_DRIVER, got %v", got)
	}
	env["MEMCACHED_HOST"] = "cache.example.com"
	if got := NeededServiceFamilies(env); len(got) != 0 {
		t.Errorf("remote memcached should need no local service, got %v", got)
	}
	p := &Project{
		Env: map[string]string{
			"BROADCAST_CONNECTION": "reverb", "BROADCAST_DRIVER": "log",
		},
		Packages: map[string]bool{"laravel/reverb": true},
	}
	for _, spec := range DefaultProcSpecs(p) {
		if spec.Name == "reverb" && !spec.Autostart {
			t.Error("BROADCAST_CONNECTION=reverb should autostart reverb")
		}
	}
}
