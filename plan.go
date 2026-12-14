package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ProcSpec is a command stoke can run in the project directory.
type ProcSpec struct {
	Name      string `json:"name"`
	Command   string `json:"command"`
	Autostart bool   `json:"autostart"`
}

// Config is read from ~/.config/stoke/config.json and then from
// .stoke.json in the project; the project file wins.
type Config struct {
	// Formulas maps a service family (mysql, postgresql, redis...) to the
	// Homebrew formula to use, e.g. {"mysql": "mysql@8.4"}.
	Formulas map[string]string `json:"formulas"`
	// Services lists extra Homebrew formulas the project needs.
	Services []string `json:"services"`
	// Processes adds commands, or replaces a default one with the same name.
	Processes []ProcSpec `json:"processes"`
	// Disable removes default processes by name.
	Disable []string `json:"disable"`
}

// LoadConfig merges the global and the project configuration files.
func LoadConfig(projectDir string) (Config, error) {
	cfg := Config{Formulas: map[string]string{}}
	paths := []string{filepath.Join(projectDir, ".stoke.json")}
	if home, err := os.UserHomeDir(); err == nil {
		global := filepath.Join(home, ".config", "stoke", "config.json")
		paths = append([]string{global}, paths...)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return cfg, err
		}
		var c Config
		if err := json.Unmarshal(data, &c); err != nil {
			return cfg, errors.New(path + ": " + err.Error())
		}
		for family, formula := range c.Formulas {
			cfg.Formulas[family] = formula
		}
		cfg.Services = append(cfg.Services, c.Services...)
		cfg.Processes = append(cfg.Processes, c.Processes...)
		cfg.Disable = append(cfg.Disable, c.Disable...)
	}
	return cfg, nil
}

// DefaultProcSpecs returns the commands a typical Laravel app wants while
// developing, based on its .env and installed packages.
func DefaultProcSpecs(p *Project) []ProcSpec {
	var specs []ProcSpec
	queue := strings.ToLower(p.Env["QUEUE_CONNECTION"])
	if p.Packages["laravel/horizon"] && queue == "redis" {
		specs = append(specs, ProcSpec{"horizon", "php artisan horizon", true})
	} else {
		specs = append(specs, ProcSpec{
			"queue", "php artisan queue:listen --tries=1 --timeout=0", queue != "sync",
		})
	}
	specs = append(specs, ProcSpec{"schedule", "php artisan schedule:work", true})
	if p.HasDevScript {
		specs = append(specs, ProcSpec{"vite", p.PackageManager + " run dev", true})
	}
	if p.Packages["laravel/reverb"] {
		broadcast := firstSet(p.Env, "BROADCAST_CONNECTION", "BROADCAST_DRIVER")
		specs = append(specs, ProcSpec{
			"reverb", "php artisan reverb:start", strings.EqualFold(broadcast, "reverb"),
		})
	}
	if p.Packages["laravel/pail"] {
		specs = append(specs, ProcSpec{"pail", "php artisan pail --timeout=0", false})
	}
	specs = append(specs, ProcSpec{"serve", "php artisan serve", false})
	return specs
}

// ApplyConfig removes disabled processes and adds or replaces configured ones.
func ApplyConfig(specs []ProcSpec, cfg Config) []ProcSpec {
	var result []ProcSpec
	for _, spec := range specs {
		if !slices.Contains(cfg.Disable, spec.Name) {
			result = append(result, spec)
		}
	}
	for _, extra := range cfg.Processes {
		i := slices.IndexFunc(result, func(s ProcSpec) bool { return s.Name == extra.Name })
		if i >= 0 {
			result[i] = extra
		} else {
			result = append(result, extra)
		}
	}
	return result
}

// NeededServiceFamilies returns the service families (mysql, postgresql,
// redis...) the project's .env points at on this machine.
func NeededServiceFamilies(env map[string]string) []string {
	var families []string
	add := func(family string) {
		if !slices.Contains(families, family) {
			families = append(families, family)
		}
	}
	if isLocalHost(env["DB_HOST"]) {
		switch strings.ToLower(env["DB_CONNECTION"]) {
		case "mysql":
			add("mysql")
		case "mariadb":
			add("mariadb")
		case "pgsql":
			add("postgresql")
		}
	}
	cache := firstSet(env, "CACHE_STORE", "CACHE_DRIVER")
	drivers := []string{
		env["QUEUE_CONNECTION"], env["SESSION_DRIVER"], cache,
		firstSet(env, "BROADCAST_CONNECTION", "BROADCAST_DRIVER"),
	}
	for _, driver := range drivers {
		if strings.EqualFold(driver, "redis") && isLocalHost(env["REDIS_HOST"]) {
			add("redis")
		}
	}
	if strings.EqualFold(cache, "memcached") && isLocalHost(env["MEMCACHED_HOST"]) {
		add("memcached")
	}
	if strings.EqualFold(env["SCOUT_DRIVER"], "meilisearch") &&
		isLocalHost(urlHost(env["MEILISEARCH_HOST"])) {
		add("meilisearch")
	}
	if env["MAIL_PORT"] == "1025" && isLocalHost(env["MAIL_HOST"]) {
		add("mailpit")
	}
	return families
}

// ResolveFormula picks the installed Homebrew service for a family.
// Configured choices win, then one that is running, then the newest
// versioned formula.
func ResolveFormula(family string, cfg Config, services []BrewService) (string, bool) {
	if formula, ok := cfg.Formulas[family]; ok {
		return formula, true
	}
	var candidates []BrewService
	for _, s := range services {
		if s.Name == family || strings.HasPrefix(s.Name, family+"@") {
			candidates = append(candidates, s)
		}
	}
	if family == "redis" && len(candidates) == 0 {
		return ResolveFormula("valkey", cfg, services)
	}
	if len(candidates) == 0 {
		return "", false
	}
	for _, c := range candidates {
		if c.Running {
			return c.Name, true
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return versionKey(candidates[i].Name) > versionKey(candidates[j].Name)
	})
	return candidates[0].Name, true
}

// versionKey orders an unversioned formula (the latest) above versioned ones.
func versionKey(name string) string {
	_, version, found := strings.Cut(name, "@")
	if !found {
		return "~"
	}
	parts := strings.Split(version, ".")
	for i, part := range parts {
		parts[i] = strings.Repeat("0", max(0, 6-len(part))) + part
	}
	return strings.Join(parts, ".")
}

// firstSet returns the value of the first key that is set, so a current key
// (CACHE_STORE) wins over the one it replaced (CACHE_DRIVER).
func firstSet(env map[string]string, keys ...string) string {
	for _, key := range keys {
		if env[key] != "" {
			return env[key]
		}
	}
	return ""
}

// urlHost returns the host name of a URL such as http://127.0.0.1:7700, or
// the value itself when it is not a URL.
func urlHost(value string) string {
	if u, err := url.Parse(value); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return value
}

func isLocalHost(host string) bool {
	switch strings.ToLower(host) {
	case "", "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}
