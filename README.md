# ssht

A small Go CLI for quick SSH connections and SOCKS proxies, driven by your
existing `~/.ssh/config`. It wraps the system `ssh` binary, so keys, ssh-agent,
`known_hosts`, and every config option keep working — `ssht` just adds a fast
host picker, background tunnel management, and an optional web UI on top.

Runs on **macOS, Linux, and Windows**.

## Features

- **Quick connect** — fuzzy-pick a host from `~/.ssh/config` (including hosts
  pulled in via `Include`) and connect, or connect directly by alias.
- **Dynamic SOCKS proxy** — start `ssh -D` as a managed background tunnel
  (this is the same thing as "dynamic local port forwarding" / a forward proxy
  through the remote host).
- **Tunnel management** — list, and stop proxies by host, port, or all at once.
- **Local web UI** — `ssht ui` opens a small browser dashboard at
  `http://127.0.0.1:7777` to browse hosts, start/stop SOCKS proxies, and tail
  per-tunnel logs. Loopback-only, no auth, no external deps.

## Prerequisites

- **Go 1.21+** to build from source. Check with `go version`.
- **OpenSSH client** (`ssh` on PATH).

| OS | Get Go | Get OpenSSH |
|---|---|---|
| **macOS** | `brew install go` or [go.dev/dl](https://go.dev/dl/) | preinstalled |
| **Linux** | distro package (e.g. `apt install golang-go`, `dnf install golang`) or [go.dev/dl](https://go.dev/dl/) | `apt install openssh-client` / `dnf install openssh-clients` |
| **Windows 10/11** | [go.dev/dl](https://go.dev/dl/) (`.msi` installer) | built-in optional feature: *Settings → Apps → Optional features → "OpenSSH Client"*. Already present on most modern installs — verify with `where ssh`. |

## Build & install

### macOS / Linux

```sh
git clone <this-repo> && cd ssh-tool
go build -o ssht .

# install on PATH (one of):
sudo mv ssht /usr/local/bin/
# or, if ~/go/bin is on PATH:
go install .
```

### Windows

Native build in PowerShell or `cmd`:

```powershell
git clone <this-repo>
cd ssh-tool
go build -o ssht.exe .

# put it somewhere on PATH, e.g.:
move ssht.exe $env:USERPROFILE\bin\
# or just run it from the repo directory: .\ssht.exe
```

### Cross-compile from another OS

```sh
GOOS=windows GOARCH=amd64 go build -o ssht.exe .          # Windows Intel/AMD
GOOS=windows GOARCH=arm64 go build -o ssht-arm64.exe .    # Windows ARM
GOOS=linux   GOARCH=amd64 go build -o ssht-linux .        # Linux x86_64
GOOS=darwin  GOARCH=arm64 go build -o ssht-mac .          # macOS Apple Silicon
```

## Usage

```
ssht                     interactive: pick a host, then connect or start a proxy
ssht <host>              connect to a host alias (ssh <host>)
ssht connect [host]      connect; picks interactively if no host given
ssht proxy [host] [-p N] start a background SOCKS proxy (ssh -D N), default 1080
ssht ls                  list active SOCKS proxies
ssht stop <host|port>    stop a proxy by host alias or local port
ssht stop --all          stop every proxy
ssht hosts               list hosts defined in ~/.ssh/config
ssht ui [-p N]           start a local web UI (default http://127.0.0.1:7777)
ssht help                show this help
```

`ssht ui` flags: `-p N` choose a port, `--no-open` don't auto-launch the
browser.

### Examples

```sh
ssht                         # fuzzy menu → pick host → Connect / Start proxy
ssht arch                    # ssh arch
ssht proxy arch              # SOCKS5 proxy on 127.0.0.1:1080 through "arch"
ssht proxy arch -p 8080      # ...on port 8080 instead
ssht ls                      # show running proxies
ssht stop 8080               # stop the proxy on port 8080
ssht stop --all              # stop everything
ssht ui                      # open the web dashboard in your browser
```

### Using the proxy

Point any SOCKS5-aware app at the local port. Traffic is tunneled through the
remote host (the remote does the DNS resolution with `--socks5-hostname`):

```sh
curl --socks5-hostname 127.0.0.1:1080 https://example.com
```

Browser / system proxy: `SOCKS5 host 127.0.0.1, port 1080`.

### Web UI

```sh
ssht ui                      # http://127.0.0.1:7777, auto-opens browser
ssht ui -p 9000              # custom port
ssht ui --no-open            # don't auto-launch the browser
```

The page has three panels:

- **Hosts** — filter and pick a host. Each row has `Proxy` (starts a SOCKS
  tunnel on the port you set), `Connect` (opens a new terminal window running
  `ssh <host>` — macOS / Windows only), and `Copy` (puts `ssh <alias>` on the
  clipboard).
- **Active tunnels** — live list with `Log` and `Stop` buttons. Refreshes
  every 3 seconds.
- **Log** — tails the per-tunnel ssh output.

The server binds to `127.0.0.1` only — it is not reachable from other machines.
There is no auth, so anyone with a local user account on the same machine can
reach it; pick a non-default port (`-p`) on shared systems.

## How it works

- **Config**: `~/.ssh/config` is parsed directly to list connectable aliases
  (pattern entries like `Host *` are skipped). `Include` directives are followed
  with `~` and glob expansion. On Windows the same file lives at
  `C:\Users\<you>\.ssh\config`.
- **Connect**: on Unix, `ssht` `exec`s `ssh <host>`, fully handing over the
  terminal — no wrapper sits between you and the session. On Windows it runs
  `ssh` as a child process and waits, since there is no `exec` equivalent.
- **Proxy**: launches `ssh -D <port> -N` detached, with
  `ExitOnForwardFailure=yes`, `ConnectTimeout=10`, and keepalives. Startup is
  confirmed by waiting until the SOCKS port actually accepts a connection (which
  only happens after authentication), so failures surface immediately with the
  relevant `ssh` output instead of a silent dead tunnel.
- **State files**:
  - **macOS / Linux**: `~/.config/ssht/tunnels.json`, logs under
    `~/.config/ssht/logs/`. Honors `XDG_CONFIG_HOME`.
  - **Windows**: `C:\Users\<you>\.config\ssht\tunnels.json` and `...\logs\`.
- **Tunnel lifecycle**: on Unix, tunnels run in their own POSIX session and are
  signalled as a process group; on Windows, `taskkill /F /T` tears down the
  process tree. `ls` prunes any tunnel whose process has exited.

## Troubleshooting

- **`ssh: not found in PATH`** — install OpenSSH (see Prerequisites) and re-open
  your shell. On Windows verify with `where ssh`.
- **Proxy fails to start, complains about auth** — background proxies need
  **non-interactive auth** (ssh key or agent). A host that requires a typed
  password/passphrase can't be backgrounded — load the key into `ssh-agent`
  first (`ssh-add ~/.ssh/id_ed25519`).
- **`local port N is already used`** — either another `ssht` tunnel is bound to
  that port (see `ssht ls`) or another app is. Use `ssht stop <port>` or pick a
  different `-p`.
- **`ssht ui` says port already in use** — pass `-p` with a free port:
  `ssht ui -p 8080`.
- **Web UI's Connect button does nothing on Linux** — by design; Linux has no
  standard "open a terminal and run X" hook. Use the **Copy** button and paste
  into your terminal.
- **Interactive picker errors on a non-tty** — `ssht`, `ssht connect`, `ssht ls`,
  and `ssht stop` assume a real terminal. In CI or scripts, use direct forms:
  `ssht <host>`, `ssht proxy <host> -p <port>`, etc.
