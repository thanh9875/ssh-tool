package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/ktr0731/go-fuzzyfinder"
)

// errCancelled is returned when the user aborts a picker (Esc / Ctrl-C).
var errCancelled = errors.New("cancelled")

// PickHost shows a fuzzy finder over hosts with a details preview pane.
func PickHost(hosts []Host) (Host, error) {
	if len(hosts) == 0 {
		return Host{}, fmt.Errorf("no hosts found in %s", sshConfigPath())
	}
	idx, err := fuzzyfinder.Find(
		hosts,
		func(i int) string { return hosts[i].Alias },
		fuzzyfinder.WithPromptString("host> "),
		fuzzyfinder.WithPreviewWindow(func(i, _, _ int) string {
			if i < 0 {
				return ""
			}
			h := hosts[i]
			return fmt.Sprintf(
				"Alias:      %s\nHostName:   %s\nUser:       %s\nPort:       %s\nIdentity:   %s\nSource:     %s",
				h.Alias, orDash(h.HostName), orDash(h.User), orDash(h.Port), orDash(h.Identity), h.Source,
			)
		}),
	)
	if err != nil {
		if errors.Is(err, fuzzyfinder.ErrAbort) {
			return Host{}, errCancelled
		}
		return Host{}, err
	}
	return hosts[idx], nil
}

// Action is a choice in the post-selection menu.
type Action int

const (
	ActionConnect Action = iota
	ActionProxy
)

// PickAction asks what to do with the chosen host.
func PickAction(host Host) (Action, error) {
	items := []string{
		"Connect (ssh " + host.Alias + ")",
		"Start SOCKS proxy (ssh -D)",
	}
	idx, err := fuzzyfinder.Find(items, func(i int) string { return items[i] },
		fuzzyfinder.WithPromptString("action> "))
	if err != nil {
		if errors.Is(err, fuzzyfinder.ErrAbort) {
			return 0, errCancelled
		}
		return 0, err
	}
	return Action(idx), nil
}

// PromptPort reads a port number from stdin, returning def if blank.
func PromptPort(def int) (int, error) {
	fmt.Printf("SOCKS local port [%d]: ", def)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return 0, err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	p, err := strconv.Atoi(line)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("invalid port %q", line)
	}
	return p, nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
