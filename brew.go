package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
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
