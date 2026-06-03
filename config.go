package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Host is a connectable alias defined in an ssh config file.
type Host struct {
	Alias    string
	HostName string
	User     string
	Port     string
	Identity string
	Source   string // config file the alias was defined in
}

// Display returns a short summary used in lists and previews.
func (h Host) Display() string {
	target := h.HostName
	if target == "" {
		target = "(from config)"
	}
	if h.User != "" {
		target = h.User + "@" + target
	}
	if h.Port != "" && h.Port != "22" {
		target += ":" + h.Port
	}
	return target
}

// sshConfigPath returns the path to the user's ssh config.
func sshConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ssh", "config")
}

// LoadHosts parses the ssh config (following Include directives) and returns
// every concrete, connectable host alias. Pattern aliases (containing * ? !)
// are skipped since they cannot be connected to by name.
func LoadHosts(path string) ([]Host, error) {
	var hosts []Host
	seen := map[string]bool{}
	visited := map[string]bool{}
	if err := parseFile(path, &hosts, seen, visited); err != nil {
		return nil, err
	}
	return hosts, nil
}

func parseFile(path string, hosts *[]Host, seen, visited map[string]bool) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if visited[abs] {
		return nil // guard against include cycles
	}
	visited[abs] = true

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // a missing include is not fatal
		}
		return err
	}
	defer f.Close()

	// current[i] points at a Host entry in *hosts that the following
	// option lines apply to (a Host line may declare several aliases).
	var current []*Host

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, args := parseLine(scanner.Text())
		if key == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "include":
			for _, pat := range args {
				for _, inc := range expandInclude(pat) {
					if err := parseFile(inc, hosts, seen, visited); err != nil {
						return err
					}
				}
			}
			current = nil
		case "host":
			current = current[:0]
			for _, alias := range args {
				if isPattern(alias) || seen[alias] {
					continue
				}
				seen[alias] = true
				*hosts = append(*hosts, Host{Alias: alias, Source: path})
				current = append(current, &(*hosts)[len(*hosts)-1])
			}
		case "hostname":
			setField(current, args, func(h *Host, v string) { h.HostName = v })
		case "user":
			setField(current, args, func(h *Host, v string) { h.User = v })
		case "port":
			setField(current, args, func(h *Host, v string) { h.Port = v })
		case "identityfile":
			setField(current, args, func(h *Host, v string) { h.Identity = v })
		}
	}
	return scanner.Err()
}

func setField(current []*Host, args []string, set func(*Host, string)) {
	if len(args) == 0 {
		return
	}
	for _, h := range current {
		set(h, args[0])
	}
}

// expandInclude resolves an Include pattern to concrete file paths,
// expanding ~ and globs. Relative paths resolve against ~/.ssh.
func expandInclude(pattern string) []string {
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(pattern, "~/") {
		pattern = filepath.Join(home, pattern[2:])
	} else if !filepath.IsAbs(pattern) {
		pattern = filepath.Join(home, ".ssh", pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil || matches == nil {
		return nil
	}
	return matches
}

// parseLine splits a config line into a keyword and its arguments,
// honoring both "Key value" and "Key=value" forms. Full-line comments
// and blank lines yield an empty key.
func parseLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return line, nil
	}
	key := line[:i]
	rest := strings.TrimLeft(line[i:], " \t=")
	return key, strings.Fields(rest)
}

func isPattern(alias string) bool {
	return strings.ContainsAny(alias, "*?!")
}
