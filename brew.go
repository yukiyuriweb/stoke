package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// BrewService is one entry of `brew services info --all --json`.
type BrewService struct {
	Name         string `json:"name"`
	Running      bool   `json:"running"`
	Registered   bool   `json:"registered"`
	PID          int    `json:"pid"`
	Status       string `json:"status"`
	ErrorLogPath string `json:"error_log_path"`
}

// ListBrewServices asks Homebrew for every formula that has a service.
func ListBrewServices() ([]BrewService, error) {
	out, err := exec.Command("brew", "services", "info", "--all", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("brew services info: %w", err)
	}
	var services []BrewService
	if err := json.Unmarshal(out, &services); err != nil {
		return nil, err
	}
	return services, nil
}

// StartBrewService runs a service without registering it to start at login,
// so it stays off after a reboot.
func StartBrewService(formula string) (string, error) {
	out, err := exec.Command("brew", "services", "run", formula).CombinedOutput()
	return string(out), err
}

// StopBrewService stops a service (and unregisters it from login).
func StopBrewService(formula string) (string, error) {
	out, err := exec.Command("brew", "services", "stop", formula).CombinedOutput()
	return string(out), err
}

// Claims records which stoke sessions rely on a service that stoke started,
// so the last session to quit stops it and services started some other way
// are left alone.
type Claims struct {
	Root string
	PID  int
}

// DefaultClaims stores claims under ~/.local/state/stoke/claims.
func DefaultClaims() Claims {
	home, _ := os.UserHomeDir()
	return Claims{
		Root: filepath.Join(home, ".local", "state", "stoke", "claims"),
		PID:  os.Getpid(),
	}
}

func (c Claims) path(formula string, pid int) string {
	return filepath.Join(c.Root, formula, strconv.Itoa(pid))
}

// Add claims formula for this session.
func (c Claims) Add(formula string) error {
	if err := os.MkdirAll(filepath.Join(c.Root, formula), 0o755); err != nil {
		return err
	}
	return os.WriteFile(c.path(formula, c.PID), nil, 0o644)
}

// Remove drops this session's claim on formula.
func (c Claims) Remove(formula string) {
	_ = os.Remove(c.path(formula, c.PID))
}

// Holds reports whether this session claims formula.
func (c Claims) Holds(formula string) bool {
	return fileExists(c.path(formula, c.PID))
}

// Others returns the live sessions, other than this one, that claim formula.
// Claims left by sessions that died are removed.
func (c Claims) Others(formula string) []int {
	entries, err := os.ReadDir(filepath.Join(c.Root, formula))
	if err != nil {
		return nil
	}
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == c.PID {
			continue
		}
		if !processAlive(pid) {
			_ = os.Remove(c.path(formula, pid))
			continue
		}
		pids = append(pids, pid)
	}
	return pids
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
