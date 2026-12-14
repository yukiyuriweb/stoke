package main

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Proc is a command stoke runs in its own process group.
type Proc struct {
	Spec ProcSpec
	Dir  string
	Log  *LogBuffer

	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	running bool
	exitMsg string
}

// NewProc prepares spec to run in dir.
func NewProc(spec ProcSpec, dir string) *Proc {
	return &Proc{Spec: spec, Dir: dir, Log: NewLogBuffer(5000)}
}

// Running reports whether the command is alive.
func (p *Proc) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// PID returns the process id, or 0 when stopped.
func (p *Proc) PID() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.running || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// ExitMessage describes how the last run ended.
func (p *Proc) ExitMessage() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitMsg
}

// Start runs the command through the user's shell with stoke's environment,
// so PATH matches the terminal stoke was started from.
func (p *Proc) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		return nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	cmd := exec.Command(shell, "-c", p.Spec.Command)
	cmd.Dir = p.Dir
	cmd.Stdout = p.Log
	cmd.Stderr = p.Log
	cmd.Env = append(os.Environ(), "FORCE_COLOR=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.Log.Println(styleDim.Render(fmt.Sprintf("$ %s", p.Spec.Command)))
	if err := cmd.Start(); err != nil {
		p.Log.Println("failed to start: " + err.Error())
		return err
	}
	p.cmd = cmd
	p.running = true
	p.exitMsg = ""
	p.done = make(chan struct{})
	go p.wait(cmd, p.done)
	dirty.Store(true)
	return nil
}

func (p *Proc) wait(cmd *exec.Cmd, done chan struct{}) {
	err := cmd.Wait()
	msg := "exited"
	if err != nil {
		msg = err.Error()
	}
	p.mu.Lock()
	p.running = false
	p.exitMsg = msg
	p.mu.Unlock()
	p.Log.Println(styleDim.Render("[" + msg + "]"))
	close(done)
	dirty.Store(true)
}

// Stop sends SIGTERM to the process group, then SIGKILL after a grace period.
func (p *Proc) Stop() {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return
	}
	pgid := p.cmd.Process.Pid
	done := p.done
	p.mu.Unlock()

	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-done
	}
}

// Restart stops and starts the command.
func (p *Proc) Restart() error {
	p.Stop()
	return p.Start()
}
