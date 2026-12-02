# SB COOP

Co-op for 1 to 4 players in Five Nights at Freddy's: Security Breach.

> **Work in progress. Not ready to play yet.**
> Follow the progress and join test sessions on Discord: https://discord.gg/Pc4rgRvV3r

> **Made with AI.** The code of SB COOP (mod, relay, launcher and tests) is written by Claude, an AI made by Anthropic. SBCOOPDEV directs the project and tests every version in the game.

*Last updated: 2 December 2026*

## How it works

Every player runs their own full game. SB COOP only shares positions and game events between PCs, so each player keeps their own areas, collisions and jumpscares. The other players appear as puppets in your game.

- One host and up to 3 friends. The host's game decides for everyone (animatronics, progress, deaths).
- Steam and Epic Games versions: supported.
- Needs UE4SS 4.0.0.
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
- **Network relay**
  - Password check, 1 host and up to 3 friends, automatic reconnection.
  - Small window to host, join or test alone.
  - Solo test: up to 3 ghost players replay your moves, so you can test without friends.

### In progress: multiplayer foundations (step 2)

- [x] Up to 4 players, each with their own Gregory and Freddy puppets (mod 0.8.0, tested outside the game)
- [x] Puppets appear and disappear by themselves when players join or leave
- [ ] First test with two real PCs (mod 0.7.0)
- [ ] In-game test of mod 0.8.0
- [x] Windows launcher 0.4.0 written: play button, mod and UE4SS install with backups, signed updates, multiplayer panel with player names and pings, guide, port test, log export (tested outside Windows, first Windows test coming)
- [ ] Version check when a player joins
- [ ] Port opening guide with pictures
- [ ] Colour and name for each player
- [ ] Player list in the game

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
| Mod | 0.8.0 | Tested outside the game, in-game test coming |
| Mod | 0.7.0 | Tested in the game (two copies of the game on one PC) |
| Relay | 0.3.0 | Window, solo test with ghost players |
| Launcher | 0.4.0 | Written and tested outside Windows, first Windows test coming |

Downloads will be on the Releases page once a version is ready for testers.

## Disclaimer

SB COOP is a fan-made mod. It is not affiliated with or endorsed by Steel Wool Studios or Scott Cawthon. You need your own copy of the game.

## License

GNU General Public License v3.0. You can use and change the code, but you must keep the authors' credits, and anything you share that is based on it must stay open source under the same license.
