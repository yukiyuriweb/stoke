package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Project describes the Laravel application stoke was started in.
type Project struct {
	Dir            string
	Name           string
	Env            map[string]string
	Packages       map[string]bool
	PackageManager string
	HasDevScript   bool
}

// FindProjectRoot walks up from start until it finds a directory holding
// an artisan file.
func FindProjectRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if fileExists(filepath.Join(dir, "artisan")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no Laravel project (artisan) found here or above")
		}
		dir = parent
	}
}

// LoadProject reads what stoke needs from the project at dir.
func LoadProject(dir string) (*Project, error) {
	env, err := ParseEnvFile(filepath.Join(dir, ".env"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if env == nil {
		env = map[string]string{}
	}
	p := &Project{
		Dir:            dir,
		Name:           filepath.Base(dir),
		Env:            env,
		Packages:       composerPackages(filepath.Join(dir, "composer.json")),
		PackageManager: detectPackageManager(dir),
		HasDevScript:   hasDevScript(filepath.Join(dir, "package.json")),
	}
	return p, nil
}

// ParseEnvFile parses a dotenv file into a map. Comments, blank lines and
// an optional "export " prefix are handled; surrounding quotes are removed.
func ParseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, value, ok := parseEnvLine(scanner.Text())
		if ok {
			env[key] = value
		}
	}
	return env, scanner.Err()
}

func parseEnvLine(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimPrefix(line, "export ")
	key, value, found := strings.Cut(line, "=")
	if !found {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') {
		if end := strings.IndexByte(value[1:], value[0]); end >= 0 {
			return key, value[1 : end+1], true
		}
	}
	if i := strings.Index(value, " #"); i >= 0 {
		value = strings.TrimSpace(value[:i])
	}
	return key, value, true
}

func composerPackages(path string) map[string]bool {
	packages := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return packages
	}
	var composer struct {
		Require    map[string]string `json:"require"`
		RequireDev map[string]string `json:"require-dev"`
	}
	if json.Unmarshal(data, &composer) != nil {
		return packages
	}
	for name := range composer.Require {
		packages[name] = true
	}
	for name := range composer.RequireDev {
		packages[name] = true
	}
	return packages
}

func detectPackageManager(dir string) string {
	locks := []struct{ file, manager string }{
		{"pnpm-lock.yaml", "pnpm"},
		{"bun.lock", "bun"},
		{"bun.lockb", "bun"},
		{"yarn.lock", "yarn"},
	}
	for _, lock := range locks {
		if fileExists(filepath.Join(dir, lock.file)) {
			return lock.manager
		}
	}
	return "npm"
}

func hasDevScript(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	_, ok := pkg.Scripts["dev"]
	return ok
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
