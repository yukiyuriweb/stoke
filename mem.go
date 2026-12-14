package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// ProcessTable maps each pid to its parent and resident size in KiB.
type ProcessTable struct {
	children map[int][]int
	rssKiB   map[int]int
}

// ReadProcessTable takes one snapshot of every process with `ps`.
func ReadProcessTable() (ProcessTable, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,rss=").Output()
	if err != nil {
		return ProcessTable{}, err
	}
	return ParseProcessTable(out), nil
}

// ParseProcessTable parses `ps -axo pid=,ppid=,rss=` output.
func ParseProcessTable(out []byte) ProcessTable {
	t := ProcessTable{children: map[int][]int{}, rssKiB: map[int]int{}}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		rss, err3 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		t.children[ppid] = append(t.children[ppid], pid)
		t.rssKiB[pid] = rss
	}
	return t
}

// TreeRSS returns the resident size in KiB of pid and all its descendants,
// and whether pid exists.
func (t ProcessTable) TreeRSS(pid int) (int, bool) {
	if _, ok := t.rssKiB[pid]; !ok || pid <= 0 {
		return 0, false
	}
	total := 0
	stack := []int{pid}
	seen := map[int]bool{}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		total += t.rssKiB[cur]
		stack = append(stack, t.children[cur]...)
	}
	return total, true
}

// FormatKiB renders a size in KiB as MB or GB.
func FormatKiB(kib int) string {
	mb := float64(kib) / 1024
	if mb >= 1024 {
		return fmt.Sprintf("%.1f GB", mb/1024)
	}
	return fmt.Sprintf("%.0f MB", mb)
}
