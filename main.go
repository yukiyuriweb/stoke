// Command stoke is a terminal UI that starts what a Laravel app needs while
// developing: Homebrew services such as MySQL, and processes such as
// queue:listen, schedule:work and Vite. Quitting stops them again.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

var version = "dev"

func main() {
	noStart := flag.Bool("n", false, "do not start anything on launch")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: stoke [-n] [dir]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	start := "."
	if flag.NArg() > 0 {
		start = flag.Arg(0)
	}
	if err := run(start, !*noStart); err != nil {
		fmt.Fprintln(os.Stderr, "stoke:", err)
		os.Exit(1)
	}
}

func run(start string, autostart bool) error {
	dir, err := FindProjectRoot(start)
	if err != nil {
		return err
	}
	project, err := LoadProject(dir)
	if err != nil {
		return err
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		return err
	}
	specs := ApplyConfig(DefaultProcSpecs(project), cfg)
	m := newModel(project, cfg, specs, autostart)

	program := tea.NewProgram(m, tea.WithAltScreen())
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM)
	go func() {
		<-signals
		program.Quit()
	}()
	_, runErr := program.Run()
	shutdown(m)
	return runErr
}

// shutdown stops every process, then each service this session claimed
// unless another stoke session still uses it.
func shutdown(m *model) {
	close(m.stopTails)
	var procs []*Proc
	for _, it := range m.procs {
		if it.proc.Running() {
			fmt.Printf("stopping %s…\n", it.proc.Spec.Name)
			procs = append(procs, it.proc)
		}
	}
	StopAll(procs)
	for _, it := range m.services {
		formula := it.svc.Formula
		if !m.claims.Holds(formula) {
			continue
		}
		m.claims.Remove(formula)
		if len(m.claims.Others(formula)) > 0 {
			fmt.Printf("leaving %s running for another stoke session\n", formula)
			continue
		}
		fmt.Printf("stopping %s…\n", formula)
		if out, err := StopBrewService(formula); err != nil {
			fmt.Fprintf(os.Stderr, "%s%v\n", out, err)
		}
	}
}
