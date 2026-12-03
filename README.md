# SB COOP

Co-op for 1 to 4 players in Five Nights at Freddy's: Security Breach.

> **Early test version (0.0.1). You can see the other players, nothing else is shared yet.**
> Follow the progress and join test sessions on Discord: https://discord.gg/Pc4rgRvV3r

> **Open source, modders welcome.** All the code is here under GPL-3.0. To help, start with the [modding guide](docs/MODDING.md): every game name we checked, the rules of the project and the open problems. Working with an AI assistant? Give it [AGENTS.md](AGENTS.md).

> **Made with AI.** The code of SB COOP (mod, launcher and tests) is written by Claude, an AI made by Anthropic. SBCOOPDEV directs the project and tests every version in the game.

*Last updated: 3 December 2026*

## Install

1. Download `sbcoop-launcher.exe` from the [latest release](https://github.com/SBCOOPDEV/SBCOOP/releases/latest).
2. Start it. It finds the game (Steam or Epic Games) by itself.
3. In **Install & updates**, install UE4SS 4.0.0, then the SB COOP mod.
4. Click **Play**. To play together, one player hosts in **Multiplayer**, the others join with the host's IP and the password.

Needs Windows 10 or 11 and the Microsoft Edge WebView2 Runtime (already on most PCs; the launcher gives the download link if it is missing).

## How it works

Every player runs their own full game. SB COOP only shares positions and game events between PCs, so each player keeps their own areas, collisions and jumpscares. The other players appear as puppets in your game.

- One host and up to 3 friends. The host's game will decide for everyone (animatronics, progress, deaths).
- Steam and Epic Games versions: supported.
- Needs UE4SS 4.0.0 (the launcher installs it).
- No online service: the host opens a UDP port, or everyone uses a gaming VPN (Radmin VPN, ZeroTier, Tailscale).
- Games are protected by a password.

## Where we are

### Done

- **Feasibility tests (step 1)**
  - Puppets of Gregory and Freddy with walking, running and crouching animations.
  - Positions sent over the network about 18 times per second (measured with two copies of the game on one PC).
  - An animatronic can be stopped and moved by the mod.
  - The real jumpscare of the game can be triggered for a player.
  - The area around a distant player stays loaded, so puppets don't fall through the floor.
- **Launcher**
  - One window: Play button, mod and UE4SS install with backups, signed updates from this page, multiplayer panel with player names and pings, guide, port test, log export.
  - Network relay built in: password check, 1 host and up to 3 friends, automatic reconnection.
  - Solo test: up to 3 ghost players replay your moves, so you can test without friends.
- **Open source**
  - Code, tests and docs public on GitHub since 3 December 2026.
  - Modding guide with every verified game name, and notes for AI assistants.

### In progress: multiplayer foundations (step 2)

- [x] Up to 4 players, each with their own Gregory and Freddy puppets (tested outside the game)
- [x] Puppets appear and disappear by themselves when players join or leave
- [x] First public release (0.0.1)
- [ ] In-game test with 4 players
- [ ] First test of the launcher on many Windows PCs
- [ ] Version check when a player joins
- [ ] Port opening guide with pictures
- [ ] Colour and name for each player
- [ ] Player list in the game

### In progress: shared animatronics (step 3)

- [x] The host's Chica is shown to every player at the same place, with her animations: walking, running, stunned, searching hiding places, rummaging (tested in the game)
- [x] During a session, the other players' own animatronics are paused and hidden
- [ ] Roxy, Monty and shattered Chica
- [ ] A staff bot that calls Chica in another player's game

### Next steps, in this order

| Step | What it brings |
|---|---|
| 3. Shared animatronics | Everyone sees Chica, Roxy and Monty at the same places. Their AI runs on the host only. |
| 4. Shared deaths | When one player is caught, everyone sees the jumpscare and the team starts again together. |
| 5. Freddy for each player | Your own Freddy, with your own battery. |
| 6. Interactions | Doors, buttons and items work the same for everyone. |
| 7. AI that chases anyone | Animatronics can chase any player, not only the host. |
| 8. The whole campaign | All 36 missions and every ending, checked one by one. |
| 9. Saves and comfort | Co-op saves, joining a game already started, performance. |
| 10. Full playthroughs | The whole game finished with 1, 2, 3 and 4 players. |

## Versions

| Part | Version | State |
|---|---|---|
| Launcher | 0.0.2 | Sends the host's animatronics to the other players. Tested on Windows with two copies of the game on one PC. |
| Mod | 0.0.2 | Puppets for up to 4 players, players see each other only in the same session, puppets of players who leave disappear, the host's Chica is shared. Tested in the game with two copies on one PC. |

Version numbers started again at 0.0.1 for the first public release. The old test versions (mod 0.1 to 0.8, relay 0.1 to 0.3, launcher 0.4) were never published.

## Repository

| Folder | Content |
|---|---|
| `launcher/` | the Windows launcher (Go + WebView2) and its network relay |
| `mod/SBCOOP/` | the UE4SS Lua mod |
| `tools/lua-harness/` | test bench of the mod with fake UE4SS functions, end-to-end tests |
| `tools/` | icon and logo tools |
| `docs/` | [how it works](docs/ARCHITECTURE.md), [modding guide](docs/MODDING.md), [building and testing](docs/BUILDING.md), [releasing](docs/RELEASING.md) |
| `AGENTS.md` | notes for AI coding assistants and the modders who use them |

## Modding and contributing

Help is welcome, from modders with or without an AI assistant.

- Start with the [modding guide](docs/MODDING.md): what we know about the game (classes, functions, assets, streaming, AI), the rules of the project, and the open problems where help is wanted.
- Using an AI assistant? Give it [AGENTS.md](AGENTS.md): it lists the hard rules (never guess a game name, Lua on the game thread only, keep the network compatible) and the commands to run the tests.
- Build and test: [BUILDING.md](docs/BUILDING.md).
- Questions and test sessions: [Discord](https://discord.gg/Pc4rgRvV3r). Bugs and ideas: [Issues](https://github.com/SBCOOPDEV/SBCOOP/issues). Changes: pull requests that say what you tested.

## Disclaimer

SB COOP is a fan-made mod. It is not affiliated with or endorsed by Steel Wool Studios or Scott Cawthon. You need your own copy of the game.

## License

GNU General Public License v3.0. You can use and change the code, but you must keep the authors' credits, and anything you share that is based on it must stay open source under the same license.

The launcher also uses: go-webview2 (MIT), go-winloader (ISC), golang.org/x/sys (BSD 3-Clause), the Go standard library (BSD 3-Clause), and the Exo 2 and JetBrains Mono fonts (SIL Open Font License 1.1). UE4SS 4.0.0 (MIT) is attached to the releases as its original zip; it is not built into the launcher.
