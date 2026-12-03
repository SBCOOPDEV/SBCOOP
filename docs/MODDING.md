# Modding guide

Everything we know about Five Nights at Freddy's: Security Breach that is useful
to work on SB COOP, and how to work on the mod without breaking it.

- How the parts talk to each other: [ARCHITECTURE.md](ARCHITECTURE.md)
- How to build and run the tests: [BUILDING.md](BUILDING.md)
- Using an AI assistant: [AGENTS.md](../AGENTS.md)

Every game name in this file (class, function, property, asset path) was checked
in UE4SS object dumps or in the game itself, on the Steam version with
UE4SS 4.0.0. If you find something that differs on your copy (Epic Games, a game
update), please open an issue.

## Rules of the project

1. **Never guess a game name.** Check it in a UE4SS dump or in the game before
   you use it. A wrong name fails silently in Lua.
2. **Lua runs on the game thread only.** Use `LoopInGameThreadWithDelay`,
   `LoopInGameThreadAfterFrames` or `ExecuteInGameThread`. `LoopAsync` alone
   crashed the game (see [Lessons learned](#lessons-learned)).
3. **Never spawn a second `Freddy_C`.** It destroys the real one. Other players'
   Freddys are visual puppets.
4. **Wrap every call into the game in `pcall`.** Objects can disappear at any
   time (level reload, game over).
5. **Keep the network compatible.** Old relays and old mods must keep working:
   add new message types, never change existing ones (see
   [ARCHITECTURE.md](ARCHITECTURE.md)).
6. **Nothing is done until it is tested**: run the test bench, then test in the
   game. Say what was tested and how.
7. Code, comments, logs and docs are in English, in simple words.
8. No game characters, official logos or game assets in the repository or in
   the launcher's images.

## Setting up

| What | Where / how |
|---|---|
| Game folder | Steam: `steamapps\common\Quarters` (internal name "Quarters", project `fnaf9`). Epic Games: the folder of the Epic install |
| Game executable | `fnaf9\Binaries\Win64\fnaf9-Win64-Shipping.exe` (UE 4.27, Shipping build); `fnaf9.exe` is the small starter |
| UE4SS | 4.0.0. Files: `Win64\dwmapi.dll` and `Win64\ue4ss\` (the launcher installs it) |
| The mod | `Win64\ue4ss\Mods\SBCOOP\` (`Scripts\main.lua`, `enabled.txt`, `watchlist.txt`) |
| Mod logs | `research_log_A.txt` (and `_B` for a second copy) in the mod folder |
| UE4SS log | `Win64\ue4ss\UE4SS.log` |
| UE4SS console | in `UE4SS-settings.ini`, section `[Debug]`: `GuiConsoleEnabled = 1`, `GuiConsoleVisible = 1` |
| Saves | `%LOCALAPPDATA%\fnaf9\Saved\SaveGames\SaveGameSlotN.sav` (GVAS, UE 4.27). Back them up before testing (the launcher's Tools page does it) |
| Crash files | `%LOCALAPPDATA%\fnaf9\Saved\Crashes\` (`CrashContext.runtime-xml`, `UE4Minidump.dmp`) |
| Remove UE4SS | delete `dwmapi.dll` and `ue4ss\` in `Win64`, or rename `dwmapi.dll` to `dwmapi.dll.off` |

### Getting a full object dump

Press **F9** in the game with the mod loaded (or Ctrl + J, UE4SS's own key). It
writes `UE4SS_ObjectDump.txt` (look next to `UE4SS.log`, or search `Win64` for
it): every loaded class, function and property, with their full paths. This is the reference to check a
name. Objects only appear in the dump when they are loaded, so dump in the area
you work on.

### Two copies of the game on one PC

You can test multiplayer alone:

- Start the game, then double-click `fnaf9.exe` again: a second copy starts.
- The first copy is **A**, the second is **B**. The mod finds this by itself
  (`instance_A.txt`).
- With the launcher, host in copy A and join `127.0.0.1` in copy B (setting
  "Game copy"). The copies see each other only in the same relay session.
- Without the relay (development tests, F11): create an empty
  `direct_mode.txt` in the mod folder, and A and B read each other's position
  directly. This stops once the relay runs in the game session. Installing the
  mod from the launcher removes the file.
- **Keys act in both copies**: UE4SS only checks the type of the window in
  front, not its process. Keep one copy open for the research keys.
- **Both copies share the save folder**: never save in copy B.
- Solo test in the launcher: up to 3 ghost players replay your own moves with a
  delay, so you can see several puppets with one game window.

## The mod's keys

The keys are research and test tools. The puppets of the other players need no
key: they appear by themselves.

| Key | What it does |
|---|---|
| F1 | Test T3, 3 presses on the nearest seeker animatronic: brain stopped, then it follows Gregory, then brain back |
| F2 | Hides or shows the puppets of the other players |
| F3 | The nearest seeker animatronic plays its own jumpscare on Gregory (`AISeeker_C:Jumpscare`). Real death |
| F4 | Progress report: missions, world state, access to Freddy |
| F5 | Player snapshot: pawn, class, parents, position, controller |
| F6 | Inventory of interesting objects: classes, instances, loaded levels |
| F7 | Turns on or off the tracing of the functions listed in `watchlist.txt` |
| F8 | Writes a numbered marker in the log (note what you do at each marker) |
| F9 | Full object dump (`UE4SS_ObjectDump.txt`) |
| F11 | Tests T2 and T5 with two copies: the nearest seeker animatronic (or else a staff bot) becomes the puppet of the other player, with a streaming viewpoint |
| F12 | Adds or removes the streaming viewpoint of the F11 puppet |

`watchlist.txt` lists functions to trace with F7, one full path per line. The
default list covers world state, missions, saves, AI sight, Freddy, jumpscares,
`Controller:Possess` and `MovieSceneSequencePlayer:Play`.

## What we know about the game

### Engine and files

- Unreal Engine 4.27 on every platform since the Ruin update.
- The content paks in `fnaf9/Content/Paks` are AES-encrypted. The community has
  published the key, so FModel or UModel can read them.
- Blueprint "logic mods" (.pak) exist for this game (for example SuperstarMode).
- The game is single player only: it expects one player everywhere (AI,
  triggers, cinematics, HUD).

### Player and Freddy

- `Gregory_C` (`/Game/Blueprints/Player/Gregory.Gregory_C`) and `Freddy_C`
  (`/Game/Blueprints/Player/Freddy.Freddy_C`) share the same parents:
  `FirstPersonCharacter_C`, then `FNAFBasePlayerCharacter`. Each has a
  `VisualSource` and a `LevelStreamViewpoint`.
- The player controller is `MainGamePC_C`.
- Useful variables: `IsSprinting`, `IsCrouched`, `CanSprint` (on
  `FirstPersonCharacter_C`), `bIsCrouched` (ACharacter).
- Useful functions: `GetVelocity`, `K2_GetActorLocation`, `K2_GetActorRotation`,
  `CapsuleComponent:GetScaledCapsuleHalfHeight`.
- Measured speeds: Gregory walks at 275 units/s and sprints at 550; Freddy moves
  at 475. Freddy driven by the AI has no `IsSprinting`: the mod treats more than
  600 units/s as running.
- Getting into Freddy: the camera goes through `FreddyEnterExitPawn_C`, then
  `MainGamePC_C` possesses `Freddy_C`. Getting out: the controller possesses
  `Gregory_C` again and `FreddyAIController_C` takes Freddy back, with the
  behavior tree `FreddyBT`.
- **Freddy is unique.** `WorldStateSystem:GetFreddyPawn` returns one Freddy. A
  second `Freddy_C` destroys the original: during its start it calls
  `SetPlayerInFreddy(false)` and `SetFreddySick(false)`, its animation blueprint
  looks for Freddys with `GetAllActorsOfClass`, then its `BeginPlay` calls
  `K2_DestroyActor` on the original.

### Assets used by the puppets

| Use | Path |
|---|---|
| Gregory model | `/Game/Model_Assets/Chars/Gregory/RIG_Gregory_.RIG_Gregory_` |
| Gregory animations | `/Game/Animations/Gregory/<name>.<name>` with `Gregory_Idle_Standard`, `Gregory_Walk_Forward`, `Gregory_Run_Forward`, `Gregory_Idle_Standard_Crouched`, `Gregory_Walk_Forward_Crouched` |
| Freddy model | `/Game/Model_Assets/Chars/Freddy/RIG_Glamrock_Freddy.RIG_Glamrock_Freddy` |
| Freddy animations | `/Game/Animations/Freddy/<name>.<name>` with `Freddy_Idle_Standard_Loop`, `Freddy_Walk`, `Freddy_Run` |
| Chica model | `/Game/Model_Assets/Chars/Chica/RIG_Glamrock_Chica.RIG_Glamrock_Chica` |
| Chica animations | `/Game/Animations/Chica/<name>.<name>` with `Chica_Idle_LOOP`, `Chica_Walk_LOOP`, `Chica_Run`, `Chica_Stun_Loop`, `Chica_Idle_ScanBoth` (also `Chica_Search_*`, `Chica_Rummage_*`, `Chica_Jumpscare`) |
| Other models seen | `/Game/Model_Assets/Chars/Shattered_Chica/RIG_Shattered_Chica`, `Endo/RIG_Endo`, `Vanny/RIG_Vanny`, `Staffbot/RIG_Staffbot` and other bots (same folder pattern, name repeated after the dot) |

- Find an asset with `StaticFindObject(path)`. If it is not in memory, load it
  with `LoadAsset(path)` (needed for `Freddy_Run`).
- Keep the **path**, not the object, between frames. An asset loaded with
  `LoadAsset` that nothing in the game uses can be freed by the garbage
  collector; look it up again right before using it (see Lessons learned).
- The models must be turned by **-90°** of yaw (checked in the game).

### Progress

Systems and functions:

- `WorldStateSystem`: `AddActivated(Name)`, `SetCanCallFreddy`,
  `SetCanEnterExitFreddy`, `SetPlayerInFreddy`, `SetFreddySick`,
  `SetWorldState`, `AddDeath`, `GetFreddyPawn`, plus change events.
- `FNAFMissionSystem`: `AddActiveMission`, `CompleteMissionTask(Name, index)`,
  `CompleteMission`, `SetMissionInfoState`, `GetAllMissionNames`,
  `GetActiveMissions`, `GetCompletedMissions`.
- `FNAFSaveGameSystem`: `SaveCheckpoint`, `LoadCheckpoint`, `AutoSave`,
  `SaveCurrentGame`, `SaveSlotName`.

Save fields (read with the UnrealEngine.Gvas parser):

- WorldStateData: `ActivatedObjects`, `bCanCallFreddy`, `bCanEnterExitFreddy`,
  `bIsInFreddy`, `bUseSickFreddy`, `bCanUsePowerStation`, `FreddyPosition`,
  `GameState`.
- GameState values: Normal, MoonManLite, MoonManIntermediate, MoonManDanger,
  RepairGame, OfficeGame, BossGame, PowerCycle.
- MissionState: `Name`, `Status` (None, Active, Complete), `InfoState`.
- FreddyUpgrades: `HasPowerUpgrade`, `HasMontyClaws`, `HasChicaBeak`,
  `HasRoxyEyes`.
- FreddyPowerSaveData and FazwatchPowerSaveData: `PowerLevel`, `MaxPowerLevel`.
  The game knows only one Freddy battery.
- AISaveData: `bShatteredChica`, `bShatteredRoxy`, `bShatteredMonty`,
  `bWorldSpawnEnabled`, `bAITeleportEnabled`, `AnimatronicStates`.
- InventorySaveData: `InventoryItems`, `Messages`, `SecurityLevel`,
  `NumFlashCharges`, `UsedPartyPassCount`.
- Root: `Hour`, `Minute`, `PlayerLocation`, `PlayerRotation`, `PowerStationID`.

The 36 campaign missions, in game order, are in
[data/missions.csv](data/missions.csv) (with empty columns to note triggers and
the co-op plan for each one). [data/activated-objects.txt](data/activated-objects.txt)
lists 40 `ActivatedObjects` read after the mission EscapeDaycare.

### AI

- Behavior trees: `AIChicaBT`, `FreddyBT`, and the staff bots' trees.
- Chica, Roxy and Monty share the class `AISeeker_C`
  (`/Game/Blueprints/AI/Seeker/AISeeker.AISeeker_C`). Classes:
  `ChicaStandard_C` → `Chica_C` → `AISeeker_C` →
  `DebuggableAICharacter_C` → `FNAFBaseAICharacter` → `FNAFBaseCharacter` →
  `Character`; `Roxy_C` and `Monty_C` (folders `AI/Seeker/Roxy`,
  `AI/Seeker/Monty`) derive from `AISeeker_C`. Controllers:
  `AIChicaController_C`, `RoxyAIController_C`, `MontyAIController_C`, all
  from `AISeekerController_C`. Staff bots are `StaffBotBase_C` (for example
  `StaffBotSecurityPatrol_C`).
- Useful `AISeeker_C` variables: `ManagedAIType` (`EFNAFAISpawnType`),
  `IsShatteredType`, `InChaseMode`, `Stunned`, `RunningSearchAnim`,
  `SearchingPOI`, `AlertStatus`, `PlayerCaptureTrigger`, `CurrentRoom`.
  Functions include `ForceJumpscarePlayer`, `ForceChasePlayer`, `TeleportAI`,
  `StunForDuration`, `SetChaseMode`, `RestartAI`.
- `EFNAFAISpawnType`: 0 Chica, 1 Roxy, 2 Monty, 3 Vanessa, 4 DJMusicMan,
  5 Endo, 6 MapBot, 7 Freddy, 8 LittleDJMusicMan, 9 VannyStaffBots,
  10 DLC_Rabbit, 11 Sun_And_Moon, 12 MaskBot, 13 HeadlessFreddy.
  `EFNAFAISubType`: 0 Normal, 1 Shattered, 2 Ruined_SingleSpawn,
  3 Ruined_Patrol, 4 None.
- `AIManagementSystem` is a `WorldSubsystem` (one per world). Among its
  functions: `SpawnAITypeAtLocation(AIType, SpawnLocation, ForceShattered)`,
  `SpawnAITypeWithTransform(AIType, SpawnTransform, ForceShattered,
  CollisionOverrideMethod, Owner)`, `GetExistingPawn(AIType,
  RequireShattered)`, `GetAllAnimatronicPawns`, `GetAllAI`,
  `SetSpawningEnabled(enable)`, `SetWorldSpawnEnabled(bEnable)`,
  `SetAITeleportEnabled(bEnable)`, `PauseManager`, `DestroyAllAI`,
  `RemoveAllCharacters`.
- **What an animatronic plays** is decided by its animation blueprint
  (`Animatronic_ABP_Chica_C`, child of `Animatronic_ABP_MASTER_C`), reached
  with `Mesh:GetAnimInstance()`. Useful variables: `isSearching` and
  `HideType` (search of a hiding place), `isRummaging` (garbage), `IsOpen`,
  `CanScan`, `ScanVariation`, `MoveSpeedInput`, `isMoving`.
- `EHideObjectType`: 0 None, 1 Table, 2 Locker, 3 PhotoBooth,
  4 FirstAidBooth, 5 Stroller, 6 ServiceCart, 7 Kiosk, 8 BeverageCart.
  Chica's search animations: `Chica_Search_Locker`, `_Photobooth`,
  `_FirstAid`, `_Stroller`, `_ServiceCart`, `_Kiosk`, `_Cart` (matched to the
  types by name; `_Cart` is taken for BeverageCart, Table has none).
  Rummaging: `Chica_Rummage_IN`, `_LOOP`, `_OUT`. Room scans:
  `Chica_Idle_ScanBoth`, `_ScanLEFT`, `_ScanRIGHT`.
- Two `ChicaStandard_C` can exist at the same time in `MAP_TheWorld` while
  only one has a controller: an animatronic without a controller is not
  active.
- Sight: `SightComponent` on animatronics, `VisualSourceComponent` on targets.
  `AIManagementSystem` is built around "the player": `AISpottedPlayer`,
  `AILostSightOfPlayer`, `SpawnAINearPlayer`.
- **Stop the AI**: `controller.BrainComponent:StopLogic(reason)`, then
  `RestartLogic()` to give it back.
- **Death on contact** goes through `PlayerCaptureTrigger`, even with the brain
  stopped. `PlayerCaptureTrigger:SetCollisionEnabled(0)` prevents it.
- **Drive an animatronic**: `controller:MoveToLocation(Dest, AcceptanceRadius,
  bStopOnOverlap, bUsePathfinding, bProjectDestinationToNavigation, bCanStrafe,
  FilterClass, bAllowPartialPath)`. The mod calls it with
  `(target, 40, false, true, true, false, nil, true)`. `MoveToActor` also works.
- **Dynamic spawns**: an animatronic is not always in the world. Early in the
  story, Chica only appears when a staff bot spots Gregory, so she exists only
  in the game of the player who was spotted.
- **Internal names differ between copies** of the game
  (`ChicaStandard_C_2147477301` in one, `ChicaStandard_C_2147479788` in the
  other). Syncing animatronics needs a network number given by the host.
- **Everything aims at "player 0".** In 3 min 30 of play: 1,170,177 calls to
  `GetPlayerPawn`, 392,673 to `GetPlayerController`, 5,494 to
  `GetPlayerCharacter` (audio, animation, Freddy, bots, HUD). Making the AI
  chase other players will probably need a C++ UE4SS mod; Lua is too slow at
  that rate.
- The spawn functions above take the parameters listed (object dump of
  03/12); they were not called by the mod yet.

### Jumpscares and death

- `Gregory_C:LethalJumpscare(ActorPerformingScare)` spawns a
  `JumpscarePawn_C` whose controller takes control.
- **`AISeeker_C:Jumpscare(Gregory)`** gives the real jumpscare (animation,
  sound, game over screen), even from 9 m away.
- After a death, `GameOverUI_C` calls `OpenLevel`: everything reloads from the
  last checkpoint.
- Controller functions: `MainGamePC_C:OnPlayerKilled`, `MainGamePC_C:OnRetry`.

### World and streaming

- Persistent map `MAP_TheWorld`. Sub-levels load on demand
  (`MAP_WorldGameplay`, `MAP_MainLobby_Gameplay`, `MAP_Daycare_Gameplay`,
  `MAP_UtiliDoorsGameplay`, `MAP_Cinematic_Daycare`…).
- Streaming is driven by `LevelLoadSubsystem` and by `LevelStreamViewpoint`
  components (`/Script/fnaf9.LevelStreamViewpoint`), which have
  `bStreamingEnable`, `bEnableStreamOnActivePawn`, `SetStreamingEnable`,
  `GetStreamingLevelNames` and `AllLevelsLoaded`.
- `UWorld.StreamingLevels` holds 319 `LevelStreamingDynamic`, about 19 loaded at
  start (`IsLevelLoaded`, `IsLevelVisible`, `GetWorldAssetPackageFName`).
- `LevelLoadSubsystem.LoadedLevels` stays empty: do not use it to know what is
  loaded. `AllLevelsLoaded` is not reliable either.
- **Keep an area loaded around an actor**: `actor:AddComponentByClass(class,
  false, transform, false)` with the `LevelStreamViewpoint` class, then set
  `bEnableStreamOnActivePawn = false`, `bStreamingEnable = true` and call
  `SetStreamingEnable(true)`. The mod does this on every puppet.

### Cinematics and debug tools

- Sequence actors are named in the sub-levels (`Sunman_Intro_Sequence`,
  `Moonman_Transformation`, `Freddy_Cinematic_Ending_Goodbye_Lobby`…). Their
  players are `LevelSequencePlayer` (seen with `NotifyOnNewObject`).
- Debug: `FNAFCheatManager`, `ChowdaDebugSubsystem`, and the controller events
  `OnToggleFlightMode` and `OnUnlockEverything`. An unused debug menu exists in
  the game, but its loader no longer works since the Ruin update.

## How the mod does things

Details of the files and the network are in [ARCHITECTURE.md](ARCHITECTURE.md).
Inside `mod/SBCOOP/Scripts/main.lua`:

- **Loops** (`game_loop`): the bridge runs every 50 ms with
  `LoopInGameThreadWithDelay`; the puppets update every frame with
  `LoopInGameThreadAfterFrames(1, …)`; `CancelDelayedAction` stops a loop. Each
  run is wrapped in `pcall` with a limited error log.
- **Keys**: `RegisterKeyBind`, then the work runs on the game thread.
- **Clock**: `GameplayStatics:GetRealTimeSeconds` (falls back on `os.clock`).
- **Spawning a puppet**:
  1. `GameplayStatics:BeginDeferredActorSpawnFromClass(ctx,
     SkeletalMeshActor, transform, 1, nil)` (1 = always spawn), then
     `FinishSpawningActor`.
  2. On its `SkeletalMeshComponent`: `SetMobility(2)`,
     `SetSkeletalMesh(mesh, true)`, `SetCollisionEnabled(0)`,
     `SetAnimationMode(1)` (single animation), then `PlayAnimation(anim, true)`
     at each state change.
  3. A `LevelStreamViewpoint` is added to it.
  4. If any step fails, nothing is kept and the mod tries again 5 s later.
- **Moving a puppet**, every frame: prediction from the received speed (at most
  0.25 s ahead), exponential smoothing (rate 12 per second), `K2_TeleportTo`;
  it jumps at once when more than 15 m (1,500 units) away or 5 m in height.
  The feet are placed with the received capsule half height.
- **Animating a puppet**: chosen from the received data, not from the puppet's
  own movement. Idle under 30 units/s, otherwise walk, or run when sprinting;
  crouched animations when the player crouches. A change must last 0.15 s
  before it is played. Gregory is hidden while the player is inside Freddy.
- **Players joining and leaving**: up to 3 remote players. Puppets with no new
  position for 3 s (game closed, loading, paused) are removed and made again
  when positions come back. A player missing from the relay for 2 s, or silent
  for 10 s, is forgotten.
- **F11 mode** (an animatronic as a puppet): `StopLogic`, capture zone off,
  `MoveToLocation` 5 times per second unless closer than 0.6 m, teleport beyond
  15 m, teleport when stuck (more than 3 m away without getting 0.5 m closer for
  4 s) or when 10 m below its target, new search every 2 s.

## Where help is wanted

The order of work is in the [README](../README.md#next-steps-in-this-order).
The big open problems:

| Step | Goal | Done when |
|---|---|---|
| Shared animatronics (in progress) | done for Chica (normal): the host sends its animatronics (message type 11), clients pause and hide their own and show the host's ones as puppets. To do: Roxy, Monty and shattered Chica (their models and animations must be checked in a dump made where they are loaded) | everyone sees the same animatronics at the same places |
| Shared deaths | the host decides one death; every PC calls the real jumpscare on its own Gregory, then everyone reloads together (the `GameOverUI_C` → `OpenLevel` flow must be intercepted) | the right jumpscare on all PCs within 100 ms; two deaths less than 1 s apart give one jumpscare |
| Freddy for each player | each player's real Freddy, others as puppets, own battery, access ruled by `bCanCallFreddy` and `bCanEnterExitFreddy` | 4 Freddys with 4 battery levels |
| Interactions | stable id per object, client asks, host checks and runs it, everyone gets the result | no item picked up twice, no door out of sync |
| AI that chases anyone | redirect "player 0" for the AI (C++ likely), or make puppets visible to the AI with `VisualSourceComponent` | each animatronic chases the right player |
| Campaign | mission by mission with [data/missions.csv](data/missions.csv); sync `AddActivated`, mission functions and `SetWorldState` from the host; cinematics for everyone | every mission works with 2 and 4 players; the 6 main endings |
| Saves | co-op save slot, joining a game already started | 20 save and load cycles without loss |

Open questions:

- Is the Epic Games version the same build, and does UE4SS 4.0.0 work on it?
- Are Gregory's third-person animations enough (jumping, interacting, hiding,
  driving)?
- How should players' Freddys look when Freddy is part of a story scene?
- How much memory do the areas kept loaded for 3 distant players cost?

Default co-op rules (to be confirmed): a death sends the whole team back to the
host's last co-op save point. Shared: missions, activated triggers, security
level and mission items, Freddy's story upgrades, game time, animatronics.
Per player: Freddy battery, Faz-Watch battery, flash charges, position, being
inside Freddy.

## Adding something

1. Find the names you need in a dump. Note in a comment where they come from.
2. Write the change in `main.lua` (and in `launcher/` if the network needs it).
   New network data: a new message type, ignored by older relays.
3. Add or update the fake UE4SS objects in `tools/lua-harness/harness_bridge.py`
   (the `MOCKS` block) and add checks for the new behaviour.
4. Run every test (see [BUILDING.md](BUILDING.md)).
5. Test in the game, ideally with two copies on one PC, and keep the logs.
6. Open a pull request that says what you tested and how.

## Lessons learned

- **Crash of 29/11**: `EXCEPTION_ACCESS_VIOLATION` inside UE4SS's Lua engine
  during `K2_GetActorLocation`, 60 s after start. The bridge ran with
  `LoopAsync`, on another thread than the game. Since every loop moved to the
  game thread, no crash.
- A second `Freddy_C` destroys the real one (see above).
- `LevelLoadSubsystem.LoadedLevels` and `AllLevelsLoaded` give wrong answers:
  compare `UWorld.StreamingLevels` with `IsLevelLoaded` instead.
- The run animation flickered while walking. It was fixed by choosing the
  animation from the received speed and sprint flag, and by sending speed and
  sprint in the bridge line.
- An animatronic or staff bot driven by `MoveToLocation` can get stuck far from
  its target (seen at 14.5 m): detect it and teleport.
- **Crash of 03/12**: `EXCEPTION_ACCESS_VIOLATION` in the game, called from
  Lua, about 35 s after the Chica puppet appeared on a client. Its walk, run,
  stun and scan animations had been loaded with `LoadAsset` and kept as Lua
  objects; Lua references do not stop Unreal's garbage collector, so they were
  freed, and `PlayAnimation` used a freed one. Fixed by keeping the paths and
  calling `StaticFindObject` (or `LoadAsset` again) right before
  `PlayAnimation`. The playing animation is kept by the puppet's component.

## Public sources

- The Cutting Room Floor (TCRF): technical notes on Security Breach (engine,
  internal name, paks, debug menu).
- UnrealEngine.Gvas on GitHub (FNAF game data model) and the Security Breach
  save editor on Nexus Mods.
- SuperstarMode on GitHub (logic mods).
- RE-UE4SS documentation: Lua API, delayed actions
  (`LoopInGameThreadWithDelay`…).
