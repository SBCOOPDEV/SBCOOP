# How SB COOP works

SB COOP has two parts that talk through small text files:

- **The mod** (`mod/SBCOOP`): a Lua mod for UE4SS 4.0.0, loaded inside
  Five Nights at Freddy's: Security Breach. It reads the position of your
  player and shows the other players as puppets.
- **The launcher** (`launcher/`): one Windows program (Go + WebView2). It finds
  the game, installs and updates the mod and UE4SS, starts the game, and runs
  the network relay that links the PCs.

Every player runs their own full copy of the game. Only positions are shared
today; nothing in your game is controlled by another PC yet.

```
 PC of player 1 (host)                         PC of player 2
 ┌─────────────────────┐                       ┌─────────────────────┐
 │ game + mod          │                       │ game + mod          │
 │   writes bridge_A   │                       │   writes bridge_A   │
 │   reads  net_in_A   │                       │   reads  net_in_A   │
 │        ▲  │         │                       │        ▲  │         │
 │        │  ▼         │      UDP (SBC1)       │        │  ▼         │
 │ launcher (relay) ◄──┼──────────────────────►┼──► launcher (relay) │
 └─────────────────────┘                       └─────────────────────┘
```

## Files between the mod and the launcher

All files live in the mod folder:
`<game>\fnaf9\Binaries\Win64\ue4ss\Mods\SBCOOP\`.

`<X>` is the copy of the game: `A` for the first copy started on this PC, `B`
for a second copy (used to test with two game windows on one PC).

| File | Written by | Content |
|---|---|---|
| `bridge_<X>.txt` | mod, 20 times per second | one bridge line: your position |
| `net_in_<X>.txt` | launcher | one line per remote player: `P<player number> <bridge line>` |
| `relais_<X>.txt` | launcher, every second | `<unix time> <hote\|client\|solo> <players>`; tells the mod the relay is running |
| `instance_<X>.txt` | mod, every second | heartbeat used to choose copy A or B |
| `research_log_<X>.txt` | mod | log of the mod |
| `anims_<X>.txt` | mod of the host, 20 times per second | the host's animatronics (see below) |
| `anims_in_<X>.txt` | launcher of a client | the same list, received from the host |

The words `hote`, `client` and `solo` in `relais_<X>.txt` are read by the mod
and stay as they are.

Players see each other only through the relay. When `relais_<X>.txt` is
missing or older than 3 seconds, the other players are removed. For development
tests with two windows on one PC and no relay, an empty `direct_mode.txt` in the
mod folder makes each copy read the other copy's `bridge_<Y>.txt` directly,
until the relay runs once in the game session.

### Bridge line

18 fields separated by spaces, ending with a new line (a line without its new
line is being written and is ignored):

```
<seq> <kind> <x> <y> <z> <yaw> <half-height> <vx> <vy> <sprint> <freddy: same 8 fields, or 8 times "-">
```

- `seq`: number that goes up at each write. A line with the same number as
  before is not new.
- `kind`: `G` Gregory on foot, `C` Gregory crouched, `F` the player is inside
  Freddy.
- `half-height`: half height of the capsule, used to put the puppet's feet on
  the ground.
- `sprint`: `1` when the player sprints.
- The second block is the player's Freddy, or `- - - - - - - -` when unknown.

## Network protocol (SBC1)

Direct UDP between the host and each client; the host forwards each player's
line to the others. Default port: 7777. Up to 4 players: the host is player 1,
clients get 2 to 4.

Each packet: `"SBC1"` + one type byte + payload. Packets are at most 1200
bytes, lines at most 400 printable ASCII characters.

| Type | Name | Direction | Payload |
|---|---|---|---|
| 1 | HELLO | client → host | none |
| 2 | CHALLENGE | host → client | 16 random bytes (nonce) |
| 3 | PROOF | client → host | HMAC-SHA256(password, nonce, "client") (32 bytes) + player name (up to 32 characters) |
| 4 | WELCOME | host → client | player number + HMAC-SHA256(password, nonce, "host") |
| 5 | REJECT | host → client | reason text |
| 6 | STATE | both | player number, sequence (uint32, big endian), bridge line |
| 7 | PING | both | 8 bytes, sent back as is in PONG |
| 8 | PONG | both | the PING payload |
| 9 | BYE | both | none when the sender stops; from the host, the number of a player who left |
| 10 | ROSTER | host → clients | count, then per player: number, ping (uint16, 0xFFFF unknown), name length, name |
| 11 | ANIMS | host → clients | the content of the host's `anims_<X>.txt`, sent when it changes |

- The password is never sent: both sides prove they know it.
- An address is ignored for 60 seconds after 5 wrong passwords. Packets are
  limited to 200 per second per address.
- A client that sends nothing for 10 seconds is removed. A client that loses
  the host says HELLO again every 2 seconds and reconnects by itself.
- No encryption: SB COOP is meant to be played between friends.
- REJECT texts stay in French on the wire (`mot de passe incorrect`,
  `partie pleine`) because the old standalone relays (sbcoop-relais 0.1.0 to
  0.3.0) display them as they are. The launcher translates them.
- PING from the host, PONG from clients, ROSTER and ANIMS were added by the
  launcher. The old standalone relays ignore unknown types, so all versions can
  play together.

### Animatronics list

Written by the host's mod, sent as is by the relay (one packet at most):

```
A <seq>
<id> <type> <flags> <x> <y> <z> <yaw> <vx> <vy>
...
E
```

- `seq` goes up at each write; a list without its last line `E` is being
  written and is ignored.
- `id`: number given by the host to each animatronic, kept while it exists.
- `type`: `EFNAFAISpawnType` (0 Chica, 1 Roxy, 2 Monty, …).
- `flags`: letters, or `-`: `V` visible, `S` shattered, `C` chasing, `T`
  stunned, `R` searching, `U` rummaging in garbage, `H` followed by one digit:
  searching a hiding place of that `EHideObjectType` (for example `VH2`: a
  locker). Readers must ignore letters they do not know.
- `x y z yaw`: position and yaw of the animatronic's model (its
  `SkeletalMeshComponent`), so the puppet needs no offset.
- `vx vy`: speed, for the animations and a short prediction.

## Mod

`mod/SBCOOP/Scripts/main.lua`, one file.

- Copy A or B is chosen at start from `instance_A.txt`.
- The loops run on the game thread (`LoopInGameThreadWithDelay`, UE4SS 4.0);
  without it the mod falls back to `LoopAsync` + `ExecuteInGameThread`.
- **Puppets**: for each remote player, a pair of `SkeletalMeshActor` is spawned
  (Gregory and Freddy models) with no AI and no collision. They follow the
  received positions with interpolation and play idle, walk, run and crouch
  animations. A puppet that cannot be spawned is tried again 5 seconds later.
  A puppet that gets no new position for 3 seconds (game closed, loading,
  paused) is removed, and made again when positions come back. A player missing
  from the relay for 2 seconds, or silent for 10 seconds, is forgotten.
- Each puppet carries a streaming viewpoint (`LevelStreamViewpoint`), so the
  area around a distant player stays loaded.
- **Animatronics (step 3)**: the host's game keeps its AI and writes its
  animatronics to `anims_<X>.txt`. A client pauses and hides its own
  animatronics (brain stopped, capture zone and collision off) and shows the
  host's ones as `SkeletalMeshActor` puppets, with idle, walk, run, stun,
  hiding place search and rummage animations. Leaving the session gives the local animatronics back.
  Only Chica (normal version) is shown for now.
- The other keys (F1 to F12) are research and test tools; they are listed at
  the top of `main.lua`. `watchlist.txt` lists the game functions traced by F7.

## Launcher

`launcher/`, Go module `sbcoop/launcher`, Go 1.24.

| File | Role |
|---|---|
| `main.go`, `webui_windows.go`, `server.go` | window (WebView2), page served on 127.0.0.1 with a random port |
| `bridge.go` | every call the page can make (`window.sbCall`) |
| `relay_core.go`, `ghosts.go` | network relay and solo test with ghost players |
| `console.go` | console mode (`-console`, or when WebView2 is missing) |
| `detect*.go`, `paths.go` | Steam and Epic Games detection, game paths |
| `install.go` | mod and UE4SS install, backups, restore |
| `selfupdate.go` | replaces the running launcher (rename, then restart) |
| `tools.go` | save backup, log export, port test, connection test |
| `notes.go`, `notes_builtin.md` | patch notes from GitHub releases, with a built-in copy |
| `internal/update` | manifest, ed25519 signatures, versions, downloads |
| `cmd/sbcoop-release` | developer tool: key pair, manifest, signature |
| `ui/` | the page (HTML, CSS, JS, fonts, icons), built into the exe |

The page calls `window.sbCall(method, args)`. Go runs the call outside the
window thread and answers with `window.__sbResolve`. During development,
`-devserver` serves the same page in a normal browser, protected by a token.

Data folder: `%LOCALAPPDATA%\SB COOP` (settings, `launcher.log`, mod backups,
downloads, release notes cache, WebView2 data).

## Updates

1. The launcher reads
   `https://github.com/SBCOOPDEV/SBCOOP/releases/latest/download/manifest.json`
   and `manifest.json.sig`.
2. The signature is checked with the ed25519 public key built into the
   launcher (`launcher/update_key.pub`). The private key never leaves the
   developer's PC.
3. The manifest gives, per channel (`stable`, `beta`), the version, address,
   size and SHA-256 of the launcher, the mod and UE4SS. Addresses must start
   with `https://github.com/SBCOOPDEV/SBCOOP/releases/download/` or
   `https://github.com/UE4SS-RE/RE-UE4SS/releases/download/`.
4. Nothing is installed until the player clicks. Every download is checked
   (size and SHA-256) before use.
5. The mod is offered as soon as the installed version differs from the
   published one: every player needs the same version.
6. The mod folder is backed up before each install (10 backups kept) and can
   be restored from the launcher.
7. The test versions before 0.0.1 used the folder `Mods\SBCoopResearch`. When
   the mod is installed, the launcher backs that folder up, removes it and
   drops its line from `ue4ss\Mods\mods.txt`, so the game never loads the mod
   twice.

The beta channel is read from the manifest of the latest normal release, so a
pre-release alone is never seen by the launcher.
