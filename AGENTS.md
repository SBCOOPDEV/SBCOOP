# Notes for AI coding assistants

This file is for AI assistants (Claude Code, Codex, Cursor, Copilot and others)
and for modders who use them. Read it before changing anything.

## The project

SB COOP is a co-op mod (1 to 4 players) for Five Nights at Freddy's: Security
Breach (Unreal Engine 4.27).

- `mod/SBCOOP/Scripts/main.lua`: the mod, Lua for UE4SS 4.0.0. One file.
- `launcher/`: the Windows launcher in Go 1.24 (WebView2 window, network relay,
  installer, signed updates). Page in `launcher/ui/`, built into the exe.
- `tools/lua-harness/`: test bench that runs the mod with fake UE4SS functions.
- `docs/`: [ARCHITECTURE.md](docs/ARCHITECTURE.md) (files, protocol, updates),
  [MODDING.md](docs/MODDING.md) (game facts, rules, open problems),
  [BUILDING.md](docs/BUILDING.md) (build and tests),
  [RELEASING.md](docs/RELEASING.md).

Each player runs a full single-player game. Players are linked by the launcher's
relay; the other players appear as puppets (`SkeletalMeshActor`).

## Hard rules

1. **Never invent a game name** (class, function, property, asset path, enum
   value). Use only names found in [docs/MODDING.md](docs/MODDING.md), in
   `main.lua`, or in a UE4SS object dump given by the user. If you need a name
   you cannot find, ask the user for a dump excerpt (`UE4SS_ObjectDump.txt`,
   made with F9 in the game) instead of guessing. Say where each new name comes
   from in a comment.
2. **Lua only on the game thread**: `LoopInGameThreadWithDelay`,
   `LoopInGameThreadAfterFrames`, `ExecuteInGameThread`. Never `LoopAsync` on
   its own: it crashed the game.
3. **Never spawn a `Freddy_C`**: a second one destroys the real Freddy.
4. Wrap every call into the game in `pcall`; check objects with `IsValid`.
   Do not keep assets loaded with `LoadAsset` as objects between frames: the
   game's garbage collector can free them (crash of 03/12). Keep the path and
   look the asset up again right before using it.
5. **Do not break compatibility** (old relays and mods must keep working):
   - the bridge line keeps its 18 fields;
   - network message types 1 to 11 keep their meaning; new data gets a new type
     (next free: 12), which older relays ignore;
   - the REJECT texts stay `mot de passe incorrect` and `partie pleine` (French,
     on purpose: old relays display them);
   - the words `hote`, `client` and `solo` in `relais_<X>.txt` stay as they are
     (the mod reads them);
   - file names in the mod folder: `bridge_<X>.txt`, `net_in_<X>.txt`,
     `relais_<X>.txt`, `instance_<X>.txt`, `research_log_<X>.txt`,
     `anims_<X>.txt`, `anims_in_<X>.txt`; the formats are in
     [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
6. **Log messages are tested**: `harness_bridge.py`, `e2e_relay.py` and
   `e2e_4.py` look for exact log texts. If you change a message, change the
   tests with it.
7. Never touch `launcher/update_key.pub`, signing keys, `manifest.json` or
   releases: only the project owner signs and publishes.
8. No secrets, no game assets, no game characters or official logos in the
   repository.
9. Code, comments, logs and docs in English, in simple words.

## Commands

Run all of them before saying a change works (details in
[docs/BUILDING.md](docs/BUILDING.md)):

```
cd launcher
gofmt -l .                      # must print nothing
go vet ./... && GOOS=windows go vet ./...
go test -race ./...
go build -o /tmp/sbcoop-launcher .
cd ..
python3 launcher/test_relay.py /tmp/sbcoop-launcher
python3 tools/lua-harness/harness_bridge.py mod/SBCOOP
python3 tools/lua-harness/e2e_relay.py mod/SBCOOP /tmp/sbcoop-launcher
python3 tools/lua-harness/e2e_4.py mod/SBCOOP /tmp/sbcoop-launcher
```

The Lua bench needs the `lupa` package or the system Lua 5.4 library. These
tests check logic only: tell the user what must still be tested in the game.

## How to work

- Read `docs/MODDING.md` first: it lists what is known about the game and what
  failed before.
- Keep changes small and focused. Follow the style of the file you edit.
- When you add behaviour to the mod, add the fake objects it needs to the
  `MOCKS` block of `tools/lua-harness/harness_bridge.py`, and checks for it.
- The game only runs on Windows. You cannot run it: give the user clear steps
  to test in the game and ask for `research_log_A.txt` afterwards.

## For modders using an AI

- Give the assistant this file, `docs/MODDING.md` and `docs/ARCHITECTURE.md`.
- When it needs a game name, paste the matching lines of your
  `UE4SS_ObjectDump.txt` (search the dump for the class name).
- When something goes wrong in the game, paste `research_log_A.txt` and the end
  of `UE4SS.log`.
- Ask it to run the tests above, and read its changes before you test them in
  the game. Back up your saves first.
