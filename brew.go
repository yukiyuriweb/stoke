package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// BrewService is one entry of `brew services info --all --json`.
type BrewService struct {
	Name         string `json:"name"`
	Running      bool   `json:"running"`
	ServiceName  string `json:"service_name"`
	Loaded       bool   `json:"loaded"`
	Registered   bool   `json:"registered"`
	PID          int    `json:"pid"`
	Status       string `json:"status"`
	LogPath      string `json:"log_path"`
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

// StartBrewService starts a service without changing whether it starts at
// login.
func StartBrewService(info BrewService) (string, error) {
	args := startArgs(info, os.Getuid())
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	return strings.Join(args, " ") + "\n" + string(out), err
}

// startArgs picks the command that starts info and leaves its login
// registration as it is:
//   - a job still loaded in launchd (stopped by `brew services kill`) cannot
//     be bootstrapped again, so launchd is asked to start it;
//   - a registered job is started with `start`, which keeps it registered;
//   - anything else is started with `run`, which does not register it.
func startArgs(info BrewService, uid int) []string {
	switch {
	case info.Loaded && info.ServiceName != "":
		target := fmt.Sprintf("gui/%d/%s", uid, info.ServiceName)
		return []string{"launchctl", "kickstart", target}
	case info.Registered:
		return []string{"brew", "services", "start", info.Name}
	default:
		return []string{"brew", "services", "run", info.Name}
	}
}

// StopBrewService stops a service without changing whether it starts at
// login.
func StopBrewService(info BrewService) (string, error) {
	if info.ServiceName == "" {
		return "", fmt.Errorf("%s: Homebrew reported no launchd label", info.Name)
	}
	args := stopArgs(info, os.Getuid())
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	return strings.Join(args, " ") + "\n" + string(out), err
}

// stopArgs unloads the job from launchd. Unlike `brew services stop`, this
// keeps the plist in ~/Library/LaunchAgents, so a registered service still
// starts at login; unlike `brew services kill`, it also stops services that
// launchd keeps alive, such as php and mysql.
func stopArgs(info BrewService, uid int) []string {
	target := fmt.Sprintf("gui/%d/%s", uid, info.ServiceName)
	return []string{"launchctl", "bootout", target}
}
