"""
Test bench for the bridge between two copies of the game (SBCOOP mod).

Simulates two copies of the game (two separate Lua states, through lupa) that
share the same mod folder, with fake UE4SS functions.
This bench checks the logic of the mod (files, A/B detection, reception,
puppets), not the real behaviour of the engine.

Usage: python harness_bridge.py path/to/SBCOOP
"""
import shutil
import sys
import tempfile
from pathlib import Path

try:
    from lupa import LuaRuntime
except ImportError:  # package missing: system Lua 5.4 through ctypes
    from minilupa import LuaRuntime

MOCKS = r"""
local function vec(x, y, z) return { X = x, Y = y, Z = z } end

local function make_actor(name, x, y, z)
    local a = { name = name, loc = vec(x, y, z), valid = true, vel = vec(0, 0, 0) }
    function a:GetVelocity() return vec(self.vel.X, self.vel.Y, self.vel.Z) end
    function a:IsValid() return self.valid end
    function a:GetFullName() return self.name end
    function a:K2_GetActorLocation() return vec(self.loc.X, self.loc.Y, self.loc.Z) end
    function a:K2_GetActorRotation() return { Pitch = 0, Yaw = 90, Roll = 0 } end
    function a:K2_TeleportTo(l, r) self.loc = vec(l.X, l.Y, l.Z); return true end
    return a
end

greg = make_actor("Gregory_C /Game/Maps/World.Gregory", 0, 0, 90)
seeker = make_actor("ChicaStandard_C /Game/Maps/World.Chica", 500, 0, 120)
local brain = { running = true }
function brain:IsValid() return true end
function brain:GetFullName() return "BrainComponent" end
function brain:StopLogic(reason) self.running = false end
function brain:RestartLogic() self.running = true end
function brain:IsRunning() return self.running end
local ctrl = { BrainComponent = brain, moves = 0 }
function ctrl:IsValid() return true end
function ctrl:GetFullName() return "AIChicaController_C" end
function ctrl:StopMovement() end
function ctrl:MoveToLocation(t, radius, stop, path, proj, strafe, filter, partial)
    assert(type(t) == "table" and t.X and t.Y and t.Z, "invalid destination")
    assert(radius == 40.0 and stop == false and path == true and proj == true and strafe == false and partial == true,
        "unexpected MoveToLocation parameters")
    self.moves = self.moves + 1
    -- the puppet covers half of the way at each order
    seeker.loc = vec((seeker.loc.X + t.X) / 2, (seeker.loc.Y + t.Y) / 2, seeker.loc.Z)
    return 1
end
mock_ctrl = ctrl
local trig = { coll = 1, overlap = true }
function trig:IsValid() return true end
function trig:GetFullName() return "PlayerCaptureTrigger" end
function trig:GetCollisionEnabled() return self.coll end
function trig:SetCollisionEnabled(v) self.coll = v end
function trig:SetGenerateOverlapEvents(v) self.overlap = v end
mock_trig = trig
function seeker:GetController() return ctrl end
seeker.PlayerCaptureTrigger = trig
seekers_present = true
-- variables and model of an AISeeker_C (object dump of 03/12), for step 3
seeker.ManagedAIType = 0          -- EFNAFAISpawnType::Chica
seeker.IsShatteredType = false
seeker.InChaseMode = false
seeker.Stunned = false
seeker.RunningSearchAnim = false
seeker.bHidden = false
seeker.collision = true
function seeker:SetActorHiddenInGame(h) self.bHidden = h end
function seeker:SetActorEnableCollision(c) self.collision = c end
local smesh = {}
function smesh:IsValid() return true end
function smesh:K2_GetComponentLocation() return vec(seeker.loc.X, seeker.loc.Y, seeker.loc.Z - 120) end
function smesh:K2_GetComponentRotation() return { Pitch = 0, Yaw = -90, Roll = 0 } end
seeker.Mesh = smesh
-- her animation blueprint (Animatronic_ABP_MASTER_C variables, dump of 03/12)
seeker_abp = { isSearching = false, HideType = 0, isRummaging = false }
function seeker_abp:IsValid() return true end
function smesh:GetAnimInstance() return seeker_abp end
mock_brain = brain

-- staff bot (no capture zone), with its own controller
staffbot = make_actor("StaffBotSecurityPatrol_C /Game/Maps/World.Bot", 800, 0, 100)
local sbrain = { running = true }
function sbrain:IsValid() return true end
function sbrain:GetFullName() return "BrainComponent" end
function sbrain:StopLogic() self.running = false end
function sbrain:RestartLogic() self.running = true end
function sbrain:IsRunning() return self.running end
local sctrl = { BrainComponent = sbrain, moves = 0 }
function sctrl:IsValid() return true end
function sctrl:GetFullName() return "StaffBotSecirutyPatrolController_C" end
function sctrl:StopMovement() end
function sctrl:MoveToLocation(t) self.moves = self.moves + 1; staffbot.loc = { X = t.X, Y = t.Y, Z = staffbot.loc.Z }; return 2 end
function staffbot:GetController() return sctrl end
staffbots_present = false
mock_sbrain = sbrain

-- streaming viewpoint (class and components)
vp_class = { name = "LevelStreamViewpoint" }
function vp_class:IsValid() return true end
function vp_class:GetFullName() return "Class /Script/fnaf9.LevelStreamViewpoint" end
comps_added, comps_destroyed = 0, 0
npc_vps, npc_vps_destroyed = 0, 0   -- viewpoints put on Chica or the bot (F11)
local function make_vp(owner)
    local c = { owner = owner, bStreamingEnable = false, bEnableStreamOnActivePawn = true, valid = true }
    function c:IsValid() return self.valid end
    function c:GetFullName() return "LevelStreamViewpoint" end
    function c:SetStreamingEnable(v) self.bStreamingEnable = v end
    function c:GetStreamingLevelNames() return { "MAP_A", "MAP_B" } end
    function c:AllLevelsLoaded() return true end
    function c:K2_DestroyComponent(obj)
        self.valid = false; comps_destroyed = comps_destroyed + 1
        if self.owner == seeker or self.owner == staffbot then npc_vps_destroyed = npc_vps_destroyed + 1 end
    end
    return c
end
function add_component(self, cls, manual, t, deferred)
    assert(cls == vp_class, "unexpected class")
    assert(manual == false and deferred == false and t.Rotation and t.Translation and t.Scale3D, "unexpected AddComponentByClass parameters")
    comps_added = comps_added + 1
    if self == seeker or self == staffbot then npc_vps = npc_vps + 1 end
    self.vp = make_vp(self)
    return self.vp
end
seeker.AddComponentByClass = add_component
staffbot.AddComponentByClass = add_component
greg.LevelStreamViewpoint = make_vp(greg)
greg.LevelStreamViewpoint.bStreamingEnable = true

gs_default = {}
function gs_default:IsValid() return true end
function gs_default:GetWorldDeltaSeconds(ctx) return 1 / 40 end
REALTIME = 0
function gs_default:GetRealTimeSeconds(ctx) return REALTIME end
lls = { LoadedLevels = { "MAP_WorldGameplay", "MAP_MainLobby_Gameplay", "MAP_Daycare_Gameplay" } }
function lls:IsValid() return true end

-- world and streaming levels
local function make_level(pkg, loaded)
    local l = { pkg = pkg, loaded = loaded }
    function l:IsValid() return true end
    function l:GetFullName() return "LevelStreamingDynamic " .. self.pkg end
    function l:IsLevelLoaded() return self.loaded end
    function l:IsLevelVisible() return self.loaded end
    function l:GetWorldAssetPackageFName() local p = self.pkg; return { ToString = function() return p end } end
    return l
end
levels = {
    lobby = make_level("/Game/Maps/MainLobby/MAP_MainLobby_Gameplay", true),
    daycare = make_level("/Game/Maps/Daycare/MAP_Daycare_Gameplay", true),
    utility = make_level("/Game/Maps/Utility/MAP_UtiliDoorsGameplay", false),
}
world = { StreamingLevels = { levels.lobby, levels.daycare, levels.utility } }
function world:IsValid() return true end
function greg:GetWorld() return world end

-- capsules, local Freddy, WorldStateSystem
local function capsule(h)
    local c = { h = h }
    function c:GetScaledCapsuleHalfHeight() return self.h end
    return c
end
greg.CapsuleComponent = capsule(90)
freddy = make_actor("Freddy_C /Game/Maps/World/MAP_TheWorld.MAP_TheWorld:PersistentLevel.Freddy_C_1", 300, 300, 150)
freddy.CapsuleComponent = capsule(150)
ws = {}
function ws:IsValid() return true end
function ws:GetFreddyPawn() return freddy end

-- classes and assets for the visual puppets
local function make_asset(path)
    local a = { path = path, freed = false }
    function a:IsValid() return not self.freed end
    function a:GetFullName() return "Asset " .. self.path end
    return a
end
assets = {}
for _, path in ipairs({
    "/Game/Model_Assets/Chars/Gregory/RIG_Gregory_.RIG_Gregory_",
    "/Game/Animations/Gregory/Gregory_Idle_Standard.Gregory_Idle_Standard",
    "/Game/Animations/Gregory/Gregory_Walk_Forward.Gregory_Walk_Forward",
    "/Game/Animations/Gregory/Gregory_Run_Forward.Gregory_Run_Forward",
    "/Game/Animations/Gregory/Gregory_Idle_Standard_Crouched.Gregory_Idle_Standard_Crouched",
    "/Game/Animations/Gregory/Gregory_Walk_Forward_Crouched.Gregory_Walk_Forward_Crouched",
    "/Game/Model_Assets/Chars/Freddy/RIG_Glamrock_Freddy.RIG_Glamrock_Freddy",
    "/Game/Animations/Freddy/Freddy_Idle_Standard_Loop.Freddy_Idle_Standard_Loop",
    "/Game/Animations/Freddy/Freddy_Walk.Freddy_Walk",
    "/Game/Model_Assets/Chars/Chica/RIG_Glamrock_Chica.RIG_Glamrock_Chica",
    "/Game/Animations/Chica/Chica_Idle_LOOP.Chica_Idle_LOOP",
    "/Game/Animations/Chica/Chica_Walk_LOOP.Chica_Walk_LOOP",
    "/Game/Animations/Chica/Chica_Run.Chica_Run",
    "/Game/Animations/Chica/Chica_Stun_Loop.Chica_Stun_Loop",
    "/Game/Animations/Chica/Chica_Idle_ScanBoth.Chica_Idle_ScanBoth",
}) do assets[path] = make_asset(path) end
-- Freddy_Run and the Chica search and rummage animations are not in memory:
-- they must go through LoadAsset. Every known asset can be loaded again after
-- the garbage collector freed it (gc_run).
loadable = { ["/Game/Animations/Freddy/Freddy_Run.Freddy_Run"] = true }
for _, n in ipairs({ "Rummage_LOOP", "Search_Locker", "Search_Photobooth", "Search_FirstAid",
                     "Search_Stroller", "Search_ServiceCart", "Search_Kiosk", "Search_Cart" }) do
    loadable["/Game/Animations/Chica/Chica_" .. n .. ".Chica_" .. n] = true
end
for path in pairs(assets) do loadable[path] = true end
loadasset_calls = 0
LoadAsset = function(path)
    loadasset_calls = loadasset_calls + 1
    if loadable[path] then
        assets[path] = assets[path] or make_asset(path)
        return assets[path]
    end
    return nil
end
-- Garbage collector of the game: frees the assets under prefix that no living
-- puppet uses (mesh or animation playing). The old objects become invalid.
freed_plays = 0
function gc_run(prefix)
    local used = {}
    for _, a in ipairs(spawned) do
        local c = a.valid and a.SkeletalMeshComponent
        if c then
            if c.mesh then used[c.mesh] = true end
            if c.anim then used[c.anim] = true end
        end
    end
    local n = 0
    for path, obj in pairs(assets) do
        if path:sub(1, #prefix) == prefix and not used[obj] then
            obj.freed = true
            assets[path] = nil
            n = n + 1
        end
    end
    return n
end
sk_class = make_asset("/Script/Engine.SkeletalMeshActor")
spawned = {}
spawn_fail = false
function gs_default:BeginDeferredActorSpawnFromClass(ctx, cls, t, mode, owner)
    if spawn_fail then return nil end
    assert(cls == sk_class and mode == 1 and t.Translation and t.Rotation and t.Scale3D, "unexpected spawn parameters")
    local a = make_actor("SkeletalMeshActor /Game/Maps/World.SkeletalMeshActor_" .. (#spawned + 1),
        t.Translation.X, t.Translation.Y, t.Translation.Z)
    local comp = { mobility = 0, mesh = nil, coll = 1, mode = 0, anim = nil, plays = 0 }
    function comp:IsValid() return true end
    function comp:SetMobility(m) self.mobility = m end
    function comp:SetSkeletalMesh(m, reinit) self.mesh = m end
    function comp:SetCollisionEnabled(c) self.coll = c end
    function comp:SetAnimationMode(m) self.mode = m end
    function comp:PlayAnimation(anim, loop)
        assert(type(loop) == "boolean")
        self.loop = loop
        -- in the game, playing a freed animation crashes (03/12, 19:55)
        if anim == nil or not anim:IsValid() then freed_plays = freed_plays + 1 end
        self.anim = anim; self.plays = self.plays + 1
    end
    a.SkeletalMeshComponent = comp
    a.hidden = false
    function a:SetActorHiddenInGame(h) self.hidden = h end
    function a:K2_DestroyActor() self.valid = false end
    function a:K2_TeleportTo(l, r) self.loc = { X = l.X, Y = l.Y, Z = l.Z }; self.yaw = r.Yaw; return true end
    a.AddComponentByClass = add_component
    table.insert(spawned, a)
    return a
end
function gs_default:FinishSpawningActor(a, t) return a end

pc = { Pawn = greg }
function pc:IsValid() return true end
function pc:GetFullName() return "MainGamePC_C" end

FindFirstOf = function(cls)
    if cls == "Gregory_C" then return greg end
    if cls == "PlayerController" then return pc end
    if cls == "LevelLoadSubsystem" then return lls end
    if cls == "WorldStateSystem" then return ws end
    if cls == "Freddy_C" then return freddy end
    return nil
end
FindAllOf = function(cls)
    if cls == "AISeeker_C" and seekers_present and seeker.valid then return { seeker } end
    if cls == "StaffBotBase_C" and staffbots_present then return { staffbot } end
    return nil
end
StaticFindObject = function(path)
    if path == "/Script/fnaf9.LevelStreamViewpoint" then return vp_class end
    if path == "/Script/Engine.Default__GameplayStatics" then return gs_default end
    if path == "/Script/Engine.SkeletalMeshActor" then return sk_class end
    if assets[path] then return assets[path] end
    return nil
end
NotifyOnNewObject = function() end
RegisterHook = function() return 1, 2 end
UnregisterHook = function() end
CreateInvalidObject = function() return nil end
DumpAllObjects = function() end
ForEachUObject = function() end
Key = setmetatable({}, { __index = function(_, k) return k end })
keybinds = {}
RegisterKeyBind = function(k, fn) keybinds[k] = fn end
loops = {}
cancelled = {}
LoopAsync = function(ms, fn) table.insert(loops, fn) end
LoopInGameThreadWithDelay = function(ms, fn) table.insert(loops, fn); return #loops end
LoopInGameThreadAfterFrames = function(n, fn) table.insert(loops, fn); return #loops end
EngineTickAvailable = true
CancelDelayedAction = function(h) cancelled[h] = true end
ExecuteInGameThread = function(fn) fn() end
CLOCK = 1000000
os.time = function() return CLOCK end
printed = {}
print = function(s) table.insert(printed, s) end

function run_loops()
    REALTIME = REALTIME + 0.033
    for i, fn in ipairs(loops) do if not cancelled[i] then fn() end end
end
function run_vis() REALTIME = REALTIME + 0.033; if loops[2] then loops[2]() end end
function press(k) keybinds[k]() end
-- valid visual puppets whose model ends with suffix
function puppets(suffix)
    local out = {}
    for _, a in ipairs(spawned) do
        local m = a.SkeletalMeshComponent and a.SkeletalMeshComponent.mesh
        if a.valid and m and m.path:sub(-#suffix) == suffix then table.insert(out, a) end
    end
    return out
end
function pick() PG = puppets("RIG_Gregory_")[1]; PF = puppets("RIG_Glamrock_Freddy")[1] end
function n_valid() local n = 0; for _, a in ipairs(spawned) do if a.valid then n = n + 1 end end; return n end
function gx_list() local t = {}; for _, a in ipairs(puppets("RIG_Gregory_")) do t[#t + 1] = string.format("%.0f", a.loc.X) end; table.sort(t); return table.concat(t, ",") end
"""


def load_instance(mod_dir: Path, clock: int, fallback: bool = False):
    lua = LuaRuntime(unpack_returned_tuples=True)
    lua.execute(MOCKS)
    if fallback:
        lua.execute("LoopInGameThreadWithDelay = nil")
    lua.globals().CLOCK = clock
    src = (mod_dir / "Scripts" / "main.lua").read_text(encoding="utf-8")
    chunk_name = "@" + str(mod_dir / "Scripts" / "main.lua")
    loader = lua.eval("function(src, name) return load(src, name) end")
    res = loader(src, chunk_name)
    fn, err = (res if isinstance(res, tuple) else (res, None))
    assert fn is not None, err
    fn()
    return lua


def tick(instances, clock, n=1):
    for _ in range(n):
        for lua in instances:
            lua.globals().CLOCK = clock
            lua.eval("run_loops()")


def log_of(mod_dir: Path, letter: str) -> str:
    p = mod_dir / f"research_log_{letter}.txt"
    return p.read_text(encoding="utf-8") if p.exists() else ""


def main():
    src_mod = Path(sys.argv[1]).resolve()
    work = Path(tempfile.mkdtemp(prefix="sbcoop_bridge_"))
    mod = work / "SBCOOP"
    shutil.copytree(src_mod, mod)
    # sections 1 to 12 test two copies on one PC without the relay
    (mod / "direct_mode.txt").write_text("", encoding="utf-8")
    clock = 1_000_000
    failures = []

    def check(cond, label):
        print(("OK   " if cond else "FAIL ") + " " + label)
        if not cond:
            failures.append(label)

    # 1. Copy A alone
    a = load_instance(mod, clock)
    tick([a], clock, 3)
    check("Copy A" in log_of(mod, "A"), "the first copy calls itself A")
    check((mod / "instance_A.txt").exists(), "heartbeat of A written")
    check((mod / "bridge_A.txt").exists(), "A writes its position")

    # 2. Copy B started 5 s later
    clock += 5
    tick([a], clock)
    b = load_instance(mod, clock)
    check("Copy B" in log_of(mod, "B"), "the second copy calls itself B")

    # Gregory of B elsewhere, to tell the positions apart
    b.eval("function() greg.loc = { X = 3000, Y = 3000, Z = 90 } end")()

    # 3. Reception: A moves, B must receive
    for i in range(5):
        clock += 1
        a.eval(f"function() greg.loc = {{ X = {100 * (i + 1)}, Y = 0, Z = 90 }} end")()
        tick([a, b], clock, 3)
    check("positions of copy A received" in log_of(mod, "B"), "B receives the positions of A")
    check("positions of copy B received" in log_of(mod, "A"), "A receives the positions of B")

    # 4. F11 while Chica does not exist yet in B: B waits
    b.eval("function() seekers_present = false end")()
    b.eval("press")("F11")
    a.eval("press")("F11")
    logb = log_of(mod, "B")
    check("PUPPET MODE FOR PLAYER A ON" in logb, "F11 turns the mode on in B")
    check("Searching every" in logb, "B waits for a puppet")
    check("Viewpoint of Gregory (reference)" in logb, "viewpoint of Gregory noted")
    loga = log_of(mod, "A")
    check("PUPPET OF PLAYER B: animatronic" in loga, "A takes Chica right away")
    check(a.eval("seeker.vp") is not None and a.eval("seeker.vp.bStreamingEnable") is True
          and a.eval("seeker.vp.bEnableStreamOnActivePawn") is False, "T5: viewpoint added and turned on in A")

    # Chica appears in B (called by a bot): B takes her
    b.eval("function() seekers_present = true end")()
    clock += 3
    tick([a, b], clock, 2)
    logb = log_of(mod, "B")
    check("PUPPET OF PLAYER A: animatronic" in logb, "B takes Chica as soon as she appears")
    check(b.eval("mock_trig.coll") == 0, "capture zone turned off")
    check(b.eval("npc_vps") == 1, "T5: one viewpoint added to Chica in B")

    # A walks to X=400, Y=200: the Chica of B follows
    a.eval("function() greg.loc = { X = 400, Y = 200, Z = 90 } end")()
    for _ in range(10):
        clock += 1
        tick([a, b], clock, 2)
    sx, sy = b.eval("seeker.loc.X"), b.eval("seeker.loc.Y")
    check(abs(sx - 400) < 70 and abs(sy - 200) < 70, f"the puppet reaches player A ({sx:.0f}, {sy:.0f})")
    check(b.eval("mock_ctrl.moves") > 0, "MoveToLocation called with the right parameters")
    logb = log_of(mod, "B")
    check("T5: FPS ~40" in logb and "loaded areas = 2 of 3" in logb, "T5 line: FPS and loaded areas of the world")
    check("areas loaded at start: 2 of 3" in logb, "areas noted at start")
    check("the viewpoint of the puppet asks for 2 areas: MAP_A, MAP_B" in logb, "areas asked for by the viewpoint")

    # an area loads in B: the log says so, with the position of the puppet
    b.eval("function() levels.utility.loaded = true; levels.daycare.loaded = false end")()
    clock += 5
    tick([a, b], clock, 2)
    logb = log_of(mod, "B")
    check("areas loaded in the last 5 s: MAP_UtiliDoorsGameplay (puppet at X=" in logb, "loading found and located")
    check("areas unloaded in the last 5 s: MAP_Daycare_Gameplay" in logb, "unloading found")

    # F12: viewpoint removed then put back
    before = b.eval("npc_vps_destroyed")
    b.eval("press")("F12")
    check(b.eval("npc_vps_destroyed") == before + 1 and "streaming viewpoint of the puppet OFF" in log_of(mod, "B"), "F12 removes the viewpoint")
    b.eval("press")("F12")
    check(b.eval("npc_vps") == 2 and "F12: streaming viewpoint of the puppet ON" in log_of(mod, "B"),
          "F12 puts the viewpoint back")

    # puppet stuck at 10 m: teleported after 4 s
    b.eval("function() mock_ctrl.MoveToLocation = function(self) self.moves = self.moves + 1; return 2 end end")()
    a.eval("function() greg.loc = { X = 1400, Y = 200, Z = 90 } end")()
    for _ in range(6):
        clock += 1
        tick([a, b], clock, 2)
    check("puppet stuck at" in log_of(mod, "B"), "stuck puppet found and put back")
    check(abs(b.eval("seeker.loc.X") - 1400) < 1, "position after being stuck")

    # 5. Huge gap: teleport
    a.eval("function() greg.loc = { X = 9000, Y = 9000, Z = 90 } end")()
    clock += 1
    tick([a, b], clock, 2)
    check("puppet teleported" in log_of(mod, "B"), "teleport beyond 1500 units")
    check(abs(b.eval("seeker.loc.X") - 9000) < 1, "position after teleport")

    # 5b. The puppet falls below its target: reported and put back
    b.eval("function() seeker.loc = { X = 9000, Y = 9000, Z = -3000 } end")()
    clock += 1
    tick([a, b], clock, 2)
    check("below its target" in log_of(mod, "B"), "falling puppet found")

    # 5c. Chica disappears in B; only a bot is left: B takes the bot
    b.eval("function() seeker.valid = false; staffbots_present = true end")()
    clock += 1
    tick([a, b], clock, 2)
    check("the puppet is gone" in log_of(mod, "B"), "puppet disappearance found")
    clock += 3
    tick([a, b], clock, 2)
    check("PUPPET OF PLAYER A: staff bot" in log_of(mod, "B"), "B falls back on a staff bot")
    check(b.eval("mock_sbrain.running") is False, "brain of the bot stopped")

    # 6. Unreadable file (being written): ignored without error
    (mod / "bridge_A.txt").write_text("", encoding="utf-8")
    tick([b], clock)
    check("ERROR" not in log_of(mod, "B"), "empty file read without error")

    # 7. A freezes: B must report it
    for _ in range(4):
        clock += 1
        tick([b], clock)
    check("no new position of copy A" in log_of(mod, "B"), "B notices that A stopped")

    # 8. F11 again in B: mode off, everything given back
    b.eval("press")("F11")
    logb = log_of(mod, "B")
    check("PUPPET MODE OFF" in logb and "RestartLogic: OK" in logb, "F11 turns the mode off and gives the brain back")
    check(b.eval("mock_sbrain.running") is True, "brain of the bot given back")
    check(b.eval("npc_vps_destroyed") >= 1, "T5: viewpoint removed")
    a.eval("press")("F11")
    check(a.eval("mock_trig.coll") == 1, "capture zone of Chica restored in A")

    # 10. Bridge format: 18 fields, Freddy known
    for _ in range(3):
        clock += 1
        tick([a, b], clock, 2)
    line = (mod / "bridge_A.txt").read_text(encoding="utf-8")
    check(len(line.split()) == 18 and line.split()[1] == "G", f"bridge line in format v3 ({line.strip()})")

    # 11. Automatic puppets (Gregory and Freddy of A in B), no key needed
    a.eval("function() greg.loc = { X = 500, Y = 500, Z = 90 } end")()
    tick([a, b], clock, 2)
    logb = log_of(mod, "B")
    check("VISUAL: copy A: making its puppets" in logb, "puppets of A made on their own in B")
    check("VISUAL: copy B: making its puppets" in log_of(mod, "A"), "and those of B in A")
    b.eval("pick")()
    check(b.eval("n_valid()") == 2 and b.eval("PG") is not None and b.eval("PF") is not None,
          "a single pair in B (Gregory and Freddy)")
    check("animation run (Freddy_Run): loaded by LoadAsset" in logb, "missing asset loaded by LoadAsset")
    check(b.eval("PG.SkeletalMeshComponent.mobility") == 2 and b.eval("PG.SkeletalMeshComponent.coll") == 0
          and b.eval("PG.SkeletalMeshComponent.mode") == 1, "mobility, collision and animation mode set")
    check(b.eval("PG.SkeletalMeshComponent.mesh.path").endswith("RIG_Gregory_"), "Gregory model set")
    check(b.eval("PF.SkeletalMeshComponent.mesh.path").endswith("RIG_Glamrock_Freddy"), "Freddy model set")
    gz = b.eval("PG.loc.Z")
    check(abs(gz - 0) < 1, f"visual Gregory placed by its feet (Z={gz:.0f})")

    # A walks: the Gregory puppet follows and walks, then idles
    # real pace: 3 visual updates (33 ms) per bridge loop (100 ms)
    a.eval("function() greg.vel = { X = 150, Y = 0, Z = 0 } end")()
    for i in range(20):
        a.eval(f"function() greg.loc = {{ X = {500 + 15 * (i + 1)}, Y = 500, Z = 90 }} end")()
        tick([a, b], clock, 1)
        b.eval("run_vis")(); b.eval("run_vis")()
    check(b.eval("PG.SkeletalMeshComponent.anim.path").endswith("Gregory_Walk_Forward"), "walk animation when A walks")
    plays_walk = b.eval("PG.SkeletalMeshComponent.plays")
    for _ in range(10):
        tick([a, b], clock, 1)
        b.eval("run_vis")(); b.eval("run_vis")()
    check(b.eval("PG.SkeletalMeshComponent.plays") == plays_walk,
          "steady walk: the animation is not restarted")
    # sprint: the IsSprinting variable gives the run
    a.eval("function() greg.IsSprinting = true; greg.vel = { X = 600, Y = 0, Z = 0 } end")()
    for _ in range(4):
        tick([a, b], clock, 1)
        b.eval("run_vis")(); b.eval("run_vis")()
    check(b.eval("PG.SkeletalMeshComponent.anim.path").endswith("Gregory_Run_Forward"), "run when A sprints")
    a.eval("function() greg.IsSprinting = false; greg.vel = { X = 0, Y = 0, Z = 0 } end")()
    for _ in range(15):
        tick([a, b], clock, 1)
    check(b.eval("PG.SkeletalMeshComponent.anim.path").endswith("Gregory_Idle_Standard"), "idle animation when A stops")
    gx = b.eval("PG.loc.X")
    check(abs(gx - 800) < 5, f"visual Gregory reaches the position of A ({gx:.0f})")
    check(abs(b.eval("PG.yaw") - 0) < 0.1, "yaw shifted by -90 (A looks at 90)")

    # A crouches: the bridge says so, the puppet takes the crouched animation
    a.eval("function() greg.bIsCrouched = true; greg.CapsuleComponent.h = 55; greg.loc = { X = 800, Y = 500, Z = 55 } end")()
    for _ in range(6):
        tick([a, b], clock, 1)
    line = (mod / "bridge_A.txt").read_text(encoding="utf-8")
    check(line.split()[1] == "C", "the bridge reports A crouched")
    check(b.eval("PG.SkeletalMeshComponent.anim.path").endswith("Gregory_Idle_Standard_Crouched"),
          "crouched animation when still")
    check(abs(b.eval("PG.loc.Z")) < 2, "feet still on the ground when crouched (smaller half height)")
    a.eval("function() greg.vel = { X = 120, Y = 0, Z = 0 } end")()
    for i in range(10):
        a.eval(f"function() greg.loc = {{ X = {800 + 12 * (i + 1)}, Y = 500, Z = 55 }} end")()
        tick([a, b], clock, 1)
        b.eval("run_vis")(); b.eval("run_vis")()
    check(b.eval("PG.SkeletalMeshComponent.anim.path").endswith("Gregory_Walk_Forward_Crouched"),
          "crouched walk")
    a.eval("function() greg.bIsCrouched = false; greg.vel = { X = 0, Y = 0, Z = 0 }; greg.CapsuleComponent.h = 90; greg.loc = { X = 920, Y = 500, Z = 90 } end")()
    for _ in range(15):
        tick([a, b], clock, 1)
    check(b.eval("PG.SkeletalMeshComponent.anim.path").endswith("Gregory_Idle_Standard"), "standing again")

    # A gets into Freddy: Gregory hidden, Freddy follows the pawn
    a.eval("function() freddy.loc = { X = 1200, Y = 600, Z = 150 }; pc.Pawn = freddy end")()
    for _ in range(10):
        tick([a, b], clock, 1)
    line = (mod / "bridge_A.txt").read_text(encoding="utf-8")
    check(line.split()[1] == "F", "the bridge reports A in Freddy")
    check(b.eval("PG.hidden") is True, "visual Gregory hidden when A is in Freddy")
    fx, fz = b.eval("PF.loc.X"), b.eval("PF.loc.Z")
    check(abs(fx - 1200) < 20 and abs(fz - 0) < 5, f"visual Freddy follows the Freddy of A ({fx:.0f}, Z={fz:.0f})")
    clock += 6
    tick([a, b], clock, 1)
    check("local Freddy valid = true" in log_of(mod, "B"), "the local Freddy of B stays valid")

    # F2: hide (pair removed, not made again while hidden), F2: show again
    b.eval("press")("F2")
    logb = log_of(mod, "B")
    check("PUPPETS OF THE OTHER PLAYERS HIDDEN" in logb and b.eval("PG.valid") is False
          and b.eval("PF.valid") is False, "F2 hides the puppets")
    for _ in range(3):
        clock += 1
        tick([a, b], clock, 2)
    check(b.eval("n_valid()") == 0, "hidden: not made again")
    b.eval("press")("F2")
    tick([a, b], clock, 2)
    b.eval("pick")()
    check("PUPPETS OF THE OTHER PLAYERS SHOWN" in log_of(mod, "B") and b.eval("n_valid()") == 2,
          "F2 shows again: a new pair")
    for _ in range(6):
        tick([a, b], clock, 1)
    fx = b.eval("PF.loc.X")
    check(b.eval("PG.hidden") is True and abs(fx - 1200) < 20, f"new pair at the right place (A in Freddy, X={fx:.0f})")
    check("ERROR" not in log_of(mod, "A") + log_of(mod, "B"), "no Lua error (visual puppets)")
    a.eval("function() pc.Pawn = greg end")()

    # 13. Network relay: A reads net_in_A.txt while relais_A.txt is fresh
    for _ in range(2):
        clock += 1
        tick([a, b], clock, 2)
    remote = "7 G 4242.0 100.0 90.0 0.0 90.0 0.0 0.0 0 - - - - - - - -"
    (mod / "relais_A.txt").write_text(f"{clock} client 1\n", encoding="utf-8")
    (mod / "net_in_A.txt").write_text("P2 " + remote + "\n", encoding="utf-8")
    clock += 1
    (mod / "relais_A.txt").write_text(f"{clock} client 1\n", encoding="utf-8")
    tick([a], clock, 2)
    remote2 = remote.replace("7 G 4242.0", "8 G 4250.0")
    (mod / "net_in_A.txt").write_text("P2 " + remote2 + "\n", encoding="utf-8")
    tick([a], clock, 2)
    loga = log_of(mod, "A")
    check("network relay found" in loga, "A finds the network relay")
    check("remote player 2 received through the relay" in loga, "A reads player 2 in net_in_A.txt")
    check("received (X=4250" in loga, "A uses the position received from the network")
    # the relay stops: the other players are removed, and the other copy's file
    # is no longer read in this game session (stopping the relay = leaving)
    (mod / "relais_A.txt").unlink()
    before = len(log_of(mod, "A"))
    for _ in range(4):
        clock += 1
        tick([a, b], clock, 2)
    tail = log_of(mod, "A")[before:]
    check("no network relay any more" in tail, "A notices that the relay stopped")
    check("positions of copy B received" not in tail and "copy B: making its puppets" not in tail
          and a.eval("n_valid()") == 0, "relay stopped: no fallback on copy B's file, no puppet left in A")

    # 14. Three remote players through the relay (one copy, separate folder)
    # The mod increases its number at each send (20 times per second), even when still:
    # so each line received carries a new number.
    work3 = Path(tempfile.mkdtemp(prefix="sbcoop_multi_"))
    mod3 = work3 / "SBCOOP"
    shutil.copytree(src_mod, mod3)
    c3 = 3_000_000
    m = load_instance(mod3, c3)
    tick([m], c3, 2)
    seqn = [0]

    def step(c, players, n=2, partial=None):
        seqn[0] += 1
        (mod3 / "relais_A.txt").write_text(f"{c} client {len(players)}\n", encoding="utf-8")
        txt = "".join(f"P{pid} {seqn[0]} G {x:.1f} 100.0 90.0 0.0 90.0 0.0 0.0 0 - - - - - - - -\n"
                      for pid, x in sorted(players.items()))
        (mod3 / "net_in_A.txt").write_text(txt + (partial or ""), encoding="utf-8")
        tick([m], c, n)
        for _ in range(3):
            m.eval("run_vis")()

    players = {2: 2000, 3: 3000, 4: 4000, 5: 5000}
    for _ in range(2):
        c3 += 1
        step(c3, players)
    logm = log_of(mod3, "A")
    check(all(f"remote player {k} received through the relay" in logm for k in (2, 3, 4)), "3 remote players read in net_in")
    check("more than 3 remote players, player 5 is ignored" in logm, "4th remote player ignored (4 players at most)")
    check(m.eval("n_valid()") == 6, f"3 pairs of puppets made ({m.eval('n_valid()')} puppets)")
    # each pair follows its player: only player 3 moves
    for i in range(8):
        c3 += 1
        players[3] = 3000 + 40 * (i + 1)
        step(c3, players)
    for _ in range(20):
        m.eval("run_vis")()
    gl = m.eval("gx_list()")
    check(gl == "2000,3320,4000", f"each pair follows its own player ({gl})")
    # partial line (being written): no effect
    c3 += 1
    step(c3, {k: players[k] for k in (2, 3, 4)}, partial="P4 99 G 1.0")
    check(m.eval("n_valid()") == 6 and "ERROR" not in log_of(mod3, "A"), "partial line without effect")
    # player 3 leaves: its pair is removed within 2 s, the others stay
    del players[3]
    for _ in range(3):
        c3 += 1
        step(c3, players)
    logm = log_of(mod3, "A")
    check("BRIDGE: player 3 left" in logm and "puppets of player 3 removed" in logm,
          "a player leaves: reported, its pair removed")
    gl = m.eval("gx_list()")
    check(m.eval("n_valid()") == 4 and gl == "2000,4000", f"the other pairs are untouched ({gl})")
    # a slot frees up: player 5 comes in; spawn fails, then new try 5 s later
    m.eval("function() spawn_fail = true end")()
    for _ in range(2):
        c3 += 1
        step(c3, players)
    logm = log_of(mod3, "A")
    check("incomplete spawn, new try in 5 s" in logm and m.eval("n_valid()") == 4,
          "failed spawn: nothing made, new try planned")
    m.eval("function() spawn_fail = false end")()
    c3 += 1
    step(c3, players)
    check(m.eval("n_valid()") == 4, "no new try before 5 s")
    m.eval("function() REALTIME = REALTIME + 6 end")()
    c3 += 1
    step(c3, players)
    gl = m.eval("gx_list()")
    check(m.eval("n_valid()") == 6 and gl == "2000,4000,5000", f"new try works after 5 s ({gl})")
    # a player silent for more than 10 s (game over, loading): removed, then made again when back
    frozen = "".join(f"P{pid} 777 G {x:.1f} 100.0 90.0 0.0 90.0 0.0 0.0 0 - - - - - - - -\n"
                     for pid, x in sorted(players.items()) if pid == 4)
    gone_at = None
    for i in range(12):
        c3 += 1
        seqn[0] += 1
        (mod3 / "relais_A.txt").write_text(f"{c3} client 3\n", encoding="utf-8")
        txt = "".join(f"P{pid} {seqn[0]} G {x:.1f} 100.0 90.0 0.0 90.0 0.0 0.0 0 - - - - - - - -\n"
                      for pid, x in sorted(players.items()) if pid != 4)
        (mod3 / "net_in_A.txt").write_text(txt + frozen, encoding="utf-8")
        tick([m], c3, 2)
        if gone_at is None and m.eval("gx_list()") == "2000,5000":
            gone_at = i + 1
    # the frozen pair goes after BRIDGE_STALE_S (3 s), not after 10 s
    check(gone_at is not None and gone_at <= 4, f"frozen player: its pair removed after {gone_at} s")
    logm = log_of(mod3, "A")
    check("no new position of player 4" in logm and "BRIDGE: player 4 left" in logm
          and m.eval("gx_list()") == "2000,5000", "player silent for 10 s: removed")
    for _ in range(3):
        c3 += 1
        step(c3, players)
    m.eval("function() REALTIME = REALTIME + 6 end")()
    c3 += 1
    step(c3, players)
    check(m.eval("gx_list()") == "2000,4000,5000", "the player is back: its pair is made again")
    # the relay stops: all pairs are removed
    (mod3 / "relais_A.txt").unlink()
    c3 += 1
    tick([m], c3, 2)
    check(m.eval("n_valid()") == 0 and "no network relay" in log_of(mod3, "A"),
          "relay stopped: all puppets removed")
    check("ERROR" not in log_of(mod3, "A"), "no Lua error (several players)")
    shutil.rmtree(work3)

    # 9. A restarts later: it becomes A again (old heartbeat)
    clock += 60
    a2 = load_instance(mod, clock)
    check(log_of(mod, "A").count("Copy A") == 2, "restart after 60 s: becomes A again")
    check("ERROR" not in log_of(mod, "A") + log_of(mod, "B"), "no Lua error in the logs")
    check("Loops: LoopInGameThreadWithDelay (game thread)" in log_of(mod, "A"),
          "loops on the game thread when UE4SS provides them")

    # 12. Fallback: UE4SS without LoopInGameThreadWithDelay -> LoopAsync + ExecuteInGameThread
    work2 = Path(tempfile.mkdtemp(prefix="sbcoop_repli_"))
    mod2 = work2 / "SBCOOP"
    shutil.copytree(src_mod, mod2)
    (mod2 / "direct_mode.txt").write_text("", encoding="utf-8")
    c2 = 2_000_000
    fa = load_instance(mod2, c2, fallback=True)
    tick([fa], c2, 2)
    c2 += 2
    fb = load_instance(mod2, c2, fallback=True)
    for i in range(4):
        c2 += 1
        fa.eval(f"function() greg.loc = {{ X = {50 * (i + 1)}, Y = 0, Z = 90 }} end")()
        tick([fa, fb], c2, 3)
    check("fallback" in log_of(mod2, "A") and "positions of copy A received" in log_of(mod2, "B"),
          "LoopAsync fallback: the bridge works")
    shutil.rmtree(work2)

    # 16. Step 3: shared animatronics. Host (copy A, folder 5) sends its Chica;
    # client (copy A, folder 6) hides its own Chica and shows the host's one.
    work5 = Path(tempfile.mkdtemp(prefix="sbcoop_anim_host_"))
    work6 = Path(tempfile.mkdtemp(prefix="sbcoop_anim_client_"))
    hmod, cmod = work5 / "SBCOOP", work6 / "SBCOOP"
    shutil.copytree(src_mod, hmod)
    shutil.copytree(src_mod, cmod)
    c5 = 5_000_000
    h = load_instance(hmod, c5)
    cl = load_instance(cmod, c5)
    (hmod / "relais_A.txt").write_text(f"{c5} hote 1\n", encoding="utf-8")
    h.eval("function() seeker.loc = { X = 1200, Y = 300, Z = 120 }; seeker.vel = { X = 0, Y = 0, Z = 0 } end")()
    tick([h], c5, 2)
    host_list = (hmod / "anims_A.txt").read_text(encoding="utf-8") if (hmod / "anims_A.txt").exists() else ""
    check(host_list.startswith("A ") and host_list.endswith("\nE\n")
          and "\n1 0 V 1200.0 300.0 0.0 -90.0 0.0 0.0\n" in host_list,
          f"host writes its Chica: number, type, flags, model position and yaw ({host_list.splitlines()[1:2]})")
    check("ANIMATRONICS: host, 1 animatronic(s) sent" in log_of(hmod, "A"), "host logs the sharing")

    def host_tick(c):
        (hmod / "relais_A.txt").write_text(f"{c} hote 1\n", encoding="utf-8")
        tick([h], c, 1)

    def relay_to_client(c):
        (cmod / "relais_A.txt").write_text(f"{c} client 1\n", encoding="utf-8")
        (cmod / "anims_in_A.txt").write_text((hmod / "anims_A.txt").read_text(encoding="utf-8"), encoding="utf-8")

    for _ in range(2):
        c5 += 1
        host_tick(c5)
        relay_to_client(c5)
        tick([cl], c5, 2)
    logc = log_of(cmod, "A")
    pose = cl.eval("(function() local c = puppets('RIG_Glamrock_Chica')[1]; "
                   "if not c then return nil end; return string.format('%.0f %.0f %.0f %.0f', c.loc.X, c.loc.Y, c.loc.Z, c.yaw) end)()")
    check(pose == "1200 300 0 -90", f"client shows the host's Chica at the model's position and yaw ({pose})")
    check(cl.eval("mock_brain.running") is False and cl.eval("mock_trig.coll") == 0
          and cl.eval("seeker.bHidden") is True and cl.eval("seeker.collision") is False,
          "client: its own Chica paused, no capture, hidden, no collision")
    check("local ChicaStandard_C" in logc and "paused and hidden" in logc, "client logs the local Chica paused")
    check(pose is not None and cl.eval("puppets('RIG_Glamrock_Chica')[1].SkeletalMeshComponent.anim.path").endswith("Chica_Idle_LOOP"),
          "Chica still: idle")
    # the game's garbage collector frees the Chica animations not playing
    # (walk, run, stun, scan): they must be loaded again, never played freed
    n_freed = cl.eval("gc_run('/Game/Animations/Chica/')")
    check(n_freed == 4, f"garbage collector frees the 4 Chica animations not playing ({n_freed})")
    # the host's Chica chases (fast move): run; then stunned: stun animation
    for flags, vel, want in (("C", 500, "Chica_Run"), ("T", 0, "Chica_Stun_Loop")):
        h.eval(f"function() seeker.InChaseMode = {'true' if flags == 'C' else 'false'}; "
               f"seeker.Stunned = {'true' if flags == 'T' else 'false'}; seeker.vel = {{ X = {vel}, Y = 0, Z = 0 }} end")()
        for _ in range(3):
            c5 += 1
            host_tick(c5)
            relay_to_client(c5)
            tick([cl], c5, 3)
            for _ in range(8):
                cl.eval("run_vis()")
        anim = cl.eval("puppets('RIG_Glamrock_Chica')[1].SkeletalMeshComponent.anim.path")
        check(anim.endswith(want), f"host's Chica {'chases' if flags == 'C' else 'is stunned'}: {want.split('_', 1)[1]} animation on the client")
        check(cl.eval("puppets('RIG_Glamrock_Chica')[1].SkeletalMeshComponent.anim:IsValid()") is True
              and cl.eval("freed_plays") == 0,
              f"{want}: freed animation loaded again before playing (no crash)")
    check("(freed by the game, loaded again)" in log_of(cmod, "A"), "client logs the animation loaded again")
    # the host's Chica searches hiding places and rummages: same animation on
    # the client (played once for a search, in a loop for rummaging)
    h.eval("function() seeker.Stunned = false; seeker.InChaseMode = false; seeker.vel = { X = 0, Y = 0, Z = 0 } end")()
    for setup, want, loop, flag in (
            ("seeker_abp.isSearching = true; seeker_abp.HideType = 2", "Chica_Search_Locker", False, " VH2 "),
            ("seeker_abp.HideType = 8", "Chica_Search_Cart", False, " VH8 "),
            ("seeker_abp.isSearching = false; seeker_abp.isRummaging = true", "Chica_Rummage_LOOP", True, " VU "),
            ("seeker_abp.isRummaging = false; seeker_abp.isSearching = true; seeker_abp.HideType = 1",
             "Chica_Idle_ScanBoth", True, " VH1 "),
            ("seeker_abp.isSearching = false", "Chica_Idle_LOOP", True, " V ")):
        h.eval(f"function() {setup} end")()
        for _ in range(3):
            c5 += 1
            host_tick(c5)
            relay_to_client(c5)
            tick([cl], c5, 3)
            for _ in range(8):
                cl.eval("run_vis()")
        sent = (hmod / "anims_A.txt").read_text(encoding="utf-8")
        comp = "puppets('RIG_Glamrock_Chica')[1].SkeletalMeshComponent"
        anim = cl.eval(comp + ".anim.path")
        check(flag in sent and anim.endswith(want) and cl.eval(comp + ".loop") is loop
              and cl.eval(comp + ".anim:IsValid()") is True,
              f"host's Chica: {setup.split(';')[-1].strip()} -> flags{flag}sent, {want} on the client, "
              f"{'loop' if loop else 'once'} ({anim.rsplit('.', 1)[-1]})")
    logh = log_of(hmod, "A")
    check("host's animatronic 1: searches a hiding place (type 2)" in logh and "host's animatronic 1: rummages" in logh
          and "host's animatronic 1: back to normal" in logh, "host logs what its Chica does")
    check("VISUAL Chica: animation search2: OK (loaded)" in log_of(cmod, "A"),
          "client loads a search animation only when needed")
    # the host's Chica disappears from the list: puppet removed
    h.eval("function() seekers_present = false end")()
    c5 += 1
    host_tick(c5)
    relay_to_client(c5)
    tick([cl], c5, 2)
    check(cl.eval("#puppets('RIG_Glamrock_Chica')") == 0, "Chica gone on the host: puppet removed on the client")
    # no new list for 3 s (host's game closed): no puppet, local Chica stays paused
    h.eval("function() seekers_present = true end")()
    c5 += 1
    host_tick(c5)
    relay_to_client(c5)
    tick([cl], c5, 2)
    for _ in range(4):
        c5 += 1
        (cmod / "relais_A.txt").write_text(f"{c5} client 1\n", encoding="utf-8")
        tick([cl], c5, 2)
    check(cl.eval("#puppets('RIG_Glamrock_Chica')") == 0 and cl.eval("mock_brain.running") is False,
          "host's list stale for 3 s: puppet removed, local Chica still paused")
    # the client leaves the session: its own Chica comes back
    (cmod / "relais_A.txt").unlink()
    c5 += 1
    tick([cl], c5, 2)
    check(cl.eval("mock_brain.running") is True and cl.eval("mock_trig.coll") == 1
          and cl.eval("seeker.bHidden") is False and cl.eval("seeker.collision") is True
          and "local animatronic(s) given back" in log_of(cmod, "A"),
          "client leaves: its own Chica given back (brain, capture, visible, collision)")
    check("ERROR" not in log_of(hmod, "A") + log_of(cmod, "A"), "no Lua error (animatronics)")
    shutil.rmtree(work5)
    shutil.rmtree(work6)

    # 15. Without direct_mode.txt (normal players): two copies on one PC do not
    # see each other until they are in the same relay session
    work4 = Path(tempfile.mkdtemp(prefix="sbcoop_nodirect_"))
    mod4 = work4 / "SBCOOP"
    shutil.copytree(src_mod, mod4)
    c4 = 4_000_000
    na = load_instance(mod4, c4)
    tick([na], c4, 2)
    c4 += 2
    nb = load_instance(mod4, c4)
    for i in range(5):
        c4 += 1
        na.eval(f"function() greg.loc = {{ X = {50 * (i + 1)}, Y = 0, Z = 90 }} end")()
        tick([na, nb], c4, 3)
    check("positions of copy" not in log_of(mod4, "A") + log_of(mod4, "B")
          and na.eval("n_valid()") == 0 and nb.eval("n_valid()") == 0,
          "no relay session: two copies on one PC do not see each other")
    shutil.rmtree(work4)

    print("\n--- log B (end) ---")
    print("\n".join(log_of(mod, "B").splitlines()[-24:]))
    shutil.rmtree(work)
    if failures:
        print(f"\n{len(failures)} failure(s)")
        sys.exit(1)
    print("\nAll checks pass.")


if __name__ == "__main__":
    main()
