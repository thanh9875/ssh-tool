package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"
)

const defaultSocksPort = 1080

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		exit(runInteractive())
	}
	switch args[0] {
	case "connect", "c":
		exit(cmdConnect(args[1:]))
	case "proxy", "p":
		exit(cmdProxy(args[1:]))
	case "ls", "list", "tunnels":
		exit(cmdList())
	case "stop":
		exit(cmdStop(args[1:]))
	case "hosts":
		exit(cmdHosts())
	case "ui", "web":
		exit(cmdUI(args[1:]))
	case "help", "-h", "--help":
		usage()
	default:
		// Bare alias shortcut: `ssht arch` connects to host "arch".
		exit(connectTo(args[0]))
	}
}

func exit(err error) {
	if err != nil {
		if errors.Is(err, errCancelled) {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "ssht: "+err.Error())
		os.Exit(1)
	}
	os.Exit(0)
}

// runInteractive: pick a host, then pick an action.
func runInteractive() error {
	host, err := pickFromConfig()
	if err != nil {
		return err
	}
	action, err := PickAction(host)
	if err != nil {
		return err
	}
	switch action {
	case ActionConnect:
		return connectTo(host.Alias)
	case ActionProxy:
		port, err := PromptPort(defaultSocksPort)
		if err != nil {
			return err
		}
		return startAndReport(host.Alias, port)
	}
	return nil
}

func cmdConnect(args []string) error {
	if len(args) > 0 {
		return connectTo(args[0])
	}
	host, err := pickFromConfig()
	if err != nil {
		return err
	}
	return connectTo(host.Alias)
}

func cmdProxy(args []string) error {
	host, port, err := parseProxyArgs(args)
	if err != nil {
		return err
	}
	if host == "" {
		h, err := pickFromConfig()
		if err != nil {
			return err
		}
		host = h.Alias
	}
	return startAndReport(host, port)
}

func cmdList() error {
	tunnels, err := ActiveTunnels()
	if err != nil {
		return err
	}
	if len(tunnels) == 0 {
		fmt.Println("No active tunnels.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "HOST\tSOCKS\tPID\tSTARTED")
	for _, t := range tunnels {
		fmt.Fprintf(w, "%s\tsocks5://127.0.0.1:%d\t%d\t%s\n", t.Host, t.LocalPort, t.PID, t.StartedAt)
	}
	return w.Flush()
}

func cmdStop(args []string) error {
	all := false
	target := ""
	for _, a := range args {
		switch a {
		case "--all", "-a":
			all = true
		default:
			target = a
		}
	}
	if !all && target == "" {
		return errors.New("usage: ssht stop <host|port> | ssht stop --all")
	}
	stopped, err := StopProxy(target, all)
	if err != nil {
		return err
	}
	if len(stopped) == 0 {
		return fmt.Errorf("no active tunnel matched %q", target)
	}
	for _, t := range stopped {
		fmt.Printf("stopped %s (socks 127.0.0.1:%d, pid %d)\n", t.Host, t.LocalPort, t.PID)
	}
	return nil
}

func cmdHosts() error {
	hosts, err := LoadHosts(sshConfigPath())
	if err != nil {
		return err
	}
	if len(hosts) == 0 {
		fmt.Printf("No hosts found in %s\n", sshConfigPath())
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ALIAS\tTARGET\tIDENTITY")
	for _, h := range hosts {
		fmt.Fprintf(w, "%s\t%s\t%s\n", h.Alias, h.Display(), orDash(h.Identity))
	}
	return w.Flush()
}

// pickFromConfig loads the ssh config and runs the host picker.
func pickFromConfig() (Host, error) {
	hosts, err := LoadHosts(sshConfigPath())
	if err != nil {
		return Host{}, err
	}
	return PickHost(hosts)
}

func startAndReport(host string, port int) error {
	t, err := StartProxy(host, port)
	if err != nil {
		return err
	}
	fmt.Printf("SOCKS proxy up: socks5://127.0.0.1:%d  ->  %s  (pid %d)\n", t.LocalPort, t.Host, t.PID)
	fmt.Printf("stop with: ssht stop %d\n", t.LocalPort)
	return nil
}

// parseProxyArgs parses `[host] [-p port]` in any order.
func parseProxyArgs(args []string) (host string, port int, err error) {
	port = defaultSocksPort
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-p" || a == "--port":
			if i+1 >= len(args) {
				return "", 0, errors.New("-p requires a port number")
			}
			i++
			port, err = parsePort(args[i])
			if err != nil {
				return "", 0, err
			}
		case len(a) > 2 && a[:2] == "-p":
			port, err = parsePort(a[2:])
			if err != nil {
				return "", 0, err
			}
		default:
			host = a
		}
	}
	return host, port, nil
}

func parsePort(s string) (int, error) {
	p, err := strconv.Atoi(s)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("invalid port %q", s)
	}
	return p, nil
}

func usage() {
	fmt.Print(`ssht — quick ssh connections and SOCKS proxies from ~/.ssh/config

Usage:
  ssht                     interactive: pick a host, then connect or start a proxy
  ssht <host>              connect to a host alias (ssh <host>)
  ssht connect [host]      connect; picks interactively if no host given
  ssht proxy [host] [-p N] start a background SOCKS proxy (ssh -D N), default port 1080
  ssht ls                  list active SOCKS proxies
  ssht stop <host|port>    stop a proxy by host alias or local port
  ssht stop --all          stop every proxy
  ssht hosts               list hosts defined in ~/.ssh/config
  ssht ui [-p N]           start a local web UI (default http://127.0.0.1:7777)
  ssht help                show this help

A SOCKS proxy lets apps route traffic through the remote host:
  curl --socks5 127.0.0.1:1080 https://example.com
Background proxies need non-interactive auth (ssh key / agent).
`)
}
