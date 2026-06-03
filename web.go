package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

//go:embed web/index.html
var webFS embed.FS

const defaultUIPort = 7777

func cmdUI(args []string) error {
	port := defaultUIPort
	openBrowser := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-p" || a == "--port":
			if i+1 >= len(args) {
				return errors.New("-p requires a port number")
			}
			i++
			p, err := parsePort(args[i])
			if err != nil {
				return err
			}
			port = p
		case strings.HasPrefix(a, "-p"):
			p, err := parsePort(a[2:])
			if err != nil {
				return err
			}
			port = p
		case a == "--no-open":
			openBrowser = false
		default:
			return fmt.Errorf("unknown ui flag: %s", a)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/api/hosts", handleHosts)
	mux.HandleFunc("/api/tunnels", handleTunnels)
	mux.HandleFunc("/api/tunnels/", handleTunnelByPort)
	mux.HandleFunc("/api/log", handleLog)
	mux.HandleFunc("/api/connect", handleConnect)

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	url := "http://" + addr
	fmt.Printf("ssht ui: %s  (Ctrl-C to stop)\n", url)
	if openBrowser {
		openInBrowser(url)
	}
	return http.ListenAndServe(addr, mux)
}

// openInBrowser launches the platform's default browser for url.
func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		// `start` is a cmd.exe builtin; the empty "" is its required title arg.
		cmd = exec.Command("cmd", "/c", "start", "", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	_ = cmd.Start()
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

func handleHosts(w http.ResponseWriter, r *http.Request) {
	hosts, err := LoadHosts(sshConfigPath())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if hosts == nil {
		hosts = []Host{}
	}
	writeJSON(w, hosts)
}

func handleTunnels(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		ts, err := ActiveTunnels()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if ts == nil {
			ts = []Tunnel{}
		}
		writeJSON(w, ts)
	case http.MethodPost:
		var req struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Host == "" {
			http.Error(w, "host required", http.StatusBadRequest)
			return
		}
		if req.Port == 0 {
			req.Port = defaultSocksPort
		}
		t, err := StartProxy(req.Host, req.Port)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, t)
	case http.MethodDelete:
		stopped, err := StopProxy("", true)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, stopped)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleTunnelByPort(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	target := strings.TrimPrefix(r.URL.Path, "/api/tunnels/")
	if target == "" {
		http.Error(w, "port required", http.StatusBadRequest)
		return
	}
	stopped, err := StopProxy(target, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(stopped) == 0 {
		http.Error(w, "no matching tunnel", http.StatusNotFound)
		return
	}
	writeJSON(w, stopped)
}

func handleLog(w http.ResponseWriter, r *http.Request) {
	port, err := strconv.Atoi(r.URL.Query().Get("port"))
	if err != nil {
		http.Error(w, "port required", http.StatusBadRequest)
		return
	}
	ts, err := ActiveTunnels()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var path string
	for _, t := range ts {
		if t.LocalPort == port {
			path = t.Log
			break
		}
	}
	if path == "" {
		http.Error(w, "no tunnel for that port", http.StatusNotFound)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(data)
}

// handleConnect opens the user's terminal app and runs `ssh <host>`.
// macOS: the ssh:// URL handler routes to Terminal.app.
// Windows: a new console window is opened running ssh.exe.
func handleConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Host string `json:"host"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Host == "" {
		http.Error(w, "host required", http.StatusBadRequest)
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "ssh://"+req.Host)
	case "windows":
		// `start "" ssh host` opens a new console window running ssh.
		cmd = exec.Command("cmd", "/c", "start", "", "ssh", req.Host)
	default:
		http.Error(w, "Connect-in-terminal is only supported on macOS and Windows; use the Copy button instead.", http.StatusNotImplemented)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
