package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Tunnel is a running background SOCKS proxy (ssh -D) we manage.
type Tunnel struct {
	Host      string `json:"host"`
	LocalPort int    `json:"local_port"`
	PID       int    `json:"pid"`
	StartedAt string `json:"started_at"`
	Log       string `json:"log"`
}

func stateDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "ssht")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "ssht")
}

func statePath() string { return filepath.Join(stateDir(), "tunnels.json") }

func loadTunnels() ([]Tunnel, error) {
	data, err := os.ReadFile(statePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var t []Tunnel
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, err
	}
	return t, nil
}

func saveTunnels(tunnels []Tunnel) error {
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(tunnels, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(statePath(), data, 0o644)
}

// ActiveTunnels returns running tunnels, pruning any whose process has
// exited and persisting the pruned list.
func ActiveTunnels() ([]Tunnel, error) {
	tunnels, err := loadTunnels()
	if err != nil {
		return nil, err
	}
	alive := tunnels[:0]
	changed := false
	for _, t := range tunnels {
		if processAlive(t.PID) {
			alive = append(alive, t)
		} else {
			changed = true
		}
	}
	if changed {
		if err := saveTunnels(alive); err != nil {
			return alive, err
		}
	}
	return alive, nil
}

// StartProxy launches a detached `ssh -D <port> -N <host>` SOCKS proxy,
// records it in state, and verifies it stays up long enough to bind.
func StartProxy(host string, port int) (Tunnel, error) {
	active, err := ActiveTunnels()
	if err != nil {
		return Tunnel{}, err
	}
	for _, t := range active {
		if t.LocalPort == port {
			return Tunnel{}, fmt.Errorf("local port %d is already used by tunnel to %q (pid %d)", port, t.Host, t.PID)
		}
	}

	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		return Tunnel{}, fmt.Errorf("ssh not found in PATH: %w", err)
	}

	if err := os.MkdirAll(filepath.Join(stateDir(), "logs"), 0o755); err != nil {
		return Tunnel{}, err
	}
	logPath := filepath.Join(stateDir(), "logs", fmt.Sprintf("%s-%d.log", sanitize(host), port))
	logFile, err := os.Create(logPath)
	if err != nil {
		return Tunnel{}, err
	}
	defer logFile.Close()

	args := []string{
		"-D", strconv.Itoa(port),
		"-N", // no remote command, forwarding only
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
		host,
	}
	cmd := exec.Command(sshPath, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	// Detach so the proxy survives our exit and can be signalled as a group.
	cmd.SysProcAttr = detachedSysProcAttr()

	if err := cmd.Start(); err != nil {
		return Tunnel{}, err
	}

	// Reap the child in a goroutine so an early exit is detected promptly
	// (an unwaited child lingers as a zombie that still looks "alive").
	// Once ssht exits, the running proxy is reparented to init.
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()

	t := Tunnel{
		Host:      host,
		LocalPort: port,
		PID:       cmd.Process.Pid,
		StartedAt: time.Now().Format(time.RFC3339),
		Log:       logPath,
	}

	// Wait until the SOCKS port actually accepts connections — ssh only
	// binds it after authentication succeeds, so this confirms the proxy
	// is truly usable. Fail fast if ssh exits (bad host, auth, port in use).
	if err := waitListening(port, 12*time.Second, exited); err != nil {
		killGroup(t.PID)
		return Tunnel{}, fmt.Errorf("%v:\n%s", err, tail(logPath))
	}

	active = append(active, t)
	if err := saveTunnels(active); err != nil {
		return t, err
	}
	return t, nil
}

// StopProxy stops tunnels matching target (a host alias or local port).
// If all is true, target is ignored and every tunnel is stopped.
// Returns the tunnels that were stopped.
func StopProxy(target string, all bool) ([]Tunnel, error) {
	active, err := ActiveTunnels()
	if err != nil {
		return nil, err
	}
	var stopped, remaining []Tunnel
	for _, t := range active {
		match := all || t.Host == target || strconv.Itoa(t.LocalPort) == target
		if match {
			killGroup(t.PID)
			stopped = append(stopped, t)
		} else {
			remaining = append(remaining, t)
		}
	}
	if len(stopped) > 0 {
		if err := saveTunnels(remaining); err != nil {
			return stopped, err
		}
	}
	return stopped, nil
}

// waitListening polls the local SOCKS port until it accepts a connection,
// returning an error if ssh exits first or the deadline passes.
func waitListening(port int, timeout time.Duration, exited <-chan struct{}) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return fmt.Errorf("proxy exited before it was ready")
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("proxy did not start listening on port %d within %s", port, timeout)
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' || r == ':' {
			return '_'
		}
		return r
	}, s)
}

// tail returns the last few lines of a file for error reporting.
func tail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "(no log available)"
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	out := strings.TrimSpace(strings.Join(lines, "\n"))
	if out == "" {
		return "(ssh produced no output; check auth — background proxies need key/agent auth)"
	}
	return out
}
