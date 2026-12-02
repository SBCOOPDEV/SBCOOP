# Building and testing

## What you need

- Go 1.24.7 or later.
- Python 3 for the test scripts, with either the `lupa` package
  (`pip install lupa`) or the system Lua 5.4 library (`liblua5.4`), used through
  `tools/lua-harness/minilupa.py` when `lupa` is missing.
- To run the launcher window: Windows 10 or 11 with the Microsoft Edge WebView2
  Runtime.

No C compiler is needed: the launcher uses `go-webview2` without cgo.

## Build the launcher

On Windows (PowerShell or cmd), in `launcher\`:

```
go build -trimpath -ldflags="-s -w -H windowsgui" -o sbcoop-launcher.exe .
```

From Linux or macOS:

```
cd launcher
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H windowsgui" -o sbcoop-launcher.exe .
```

The icon comes from `launcher/rsrc_windows_amd64.syso`, already in the
repository. To make it again from a square PNG:

```
python3 tools/make_syso.py launcher/assets/app-icon.png launcher/rsrc_windows_amd64.syso
```

Useful options of the launcher:

| Option | Effect |
|---|---|
| `-console` | console mode: host, join or solo test without the window |
| `-host`, `-join <ip>`, `-port`, `-password`, `-name`, `-copy A\|B`, `-dir <mod folder>`, `-ghosts <n>` | start the relay directly (console) |
| `-devserver` | serve the page in a normal browser, for UI work |

The French names of the old standalone relay (`-heberger`, `-rejoindre`,
`-mdp`, `-exemplaire`, `-nom`, `-dossier`, `-fantomes`) still work.

## Build the developer tool

```
cd launcher
GOOS=windows GOARCH=amd64 go build -trimpath -o sbcoop-release.exe ./cmd/sbcoop-release
```

See [RELEASING.md](RELEASING.md).

## Tests

All commands from the root of the repository.

Go tests (launcher, relay, update system):

```
cd launcher
go vet ./...
GOOS=windows go vet ./...
go test -race ./...
```

`-race` needs a C compiler on Windows; leave it out if you have none.

Build the launcher for the machine you test on (Linux here), then run the
network and Lua tests against it:

```
cd launcher && go build -o /tmp/sbcoop-launcher . && cd ..
python3 launcher/test_relay.py /tmp/sbcoop-launcher
python3 tools/lua-harness/harness_bridge.py mod/SBCOOP
python3 tools/lua-harness/e2e_relay.py mod/SBCOOP /tmp/sbcoop-launcher
python3 tools/lua-harness/e2e_4.py mod/SBCOOP /tmp/sbcoop-launcher
```

| Test | What it checks |
|---|---|
| `test_relay.py` | relay over local UDP: one PC, wrong password, 3 players, departures, reconnection, SIGTERM, solo test with ghosts |
| `harness_bridge.py` | the Lua mod with fake UE4SS functions: copies A and B, puppets, animations, streaming viewpoints, relay files, up to 4 players |
| `e2e_relay.py` | two simulated mods linked by two real relays |
| `e2e_4.py` | four simulated mods (like 4 PCs) linked by four real relays |
| `test_interop.py` | the launcher with the old standalone relays 0.1.0 and 0.3.0 (their binaries are not in this repository) |

These tests check the logic of the mod and the relay. They do not replace a
test in the real game.
