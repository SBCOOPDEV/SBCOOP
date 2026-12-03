--[[
  SBCOOP - UE4SS mod of SB COOP for Security Breach (phases 1 and 2)

  Phase 2: the other players (up to 3) appear by themselves as visual puppets
  as soon as their positions arrive, from the network relay or from the other
  copy of the game on this PC.
  The rest of the mod watches the game and writes logs (research tools).

  Keys:
    F1  TEST T3, 3 presses on the nearest seeker animatronic:
        brain stopped, then it follows Gregory, driven by the mod, then brain back.
    F2  Hides or shows the puppets of the other players (3D model and
        animations, no logic, one Gregory + Freddy pair per player).
        Shown by default. The old test of a second Freddy_C (clone_step)
        is no longer bound to a key.
    F3  TEST: the nearest seeker animatronic (Chica, Roxy or Monty) plays its
        own jumpscare on Gregory (AISeeker_C:Jumpscare). Real death.
    F4  Progress report (missions, world state, access to Freddy)
    F5  Player snapshot (pawn, class, parents, position, controller)
    F6  Inventory of interesting objects (classes, instances, loaded levels)
    F7  Turns on / off the tracing of the functions listed in watchlist.txt
    F8  Writes a numbered marker in the log (note what you do at each marker)
    F9  Full object dump (UE4SS_ObjectDump.txt), like CTRL + J
    F11 TESTS T2 and T5 on one PC (two copies of the game open):
        the nearest seeker animatronic (or else a staff bot) becomes the
        puppet of the player in the other window, with a streaming viewpoint.
        Waits if there is none. F11 again: everything is given back.
    F12 Adds or removes the streaming viewpoint of the puppet (test T5).

  Two copies of the game can run at the same time. The first one started is
  copy A, the second one copy B. Players see each other only in the same relay
  session (host in A, join 127.0.0.1 in B). For development tests without the
  relay, an empty direct_mode.txt in the mod folder lets each copy read the
  other copy's file, until the relay runs once in the game session.
  Logs: research_log_A.txt and research_log_B.txt, in the mod folder.

  Warning: UE4SS only checks the type of the window in front. A key pressed
  in one game window can act in both copies. For F1 to F9, keep only one
  copy open.
]]

local MOD_NAME = "SBCOOP"
local MOD_VERSION = "0.0.2"

---------------------------------------------------------------------------
-- Paths and log
---------------------------------------------------------------------------

local function mod_dir()
    -- Mod folder, found from the path of this file (...\SBCOOP\Scripts\main.lua)
    local source = debug.getinfo(1, "S").source or ""
    source = source:gsub("^@", "")
    local dir = source:match("^(.*)[/\\]Scripts[/\\][^/\\]+$")
    return dir or "."
end

local MOD_DIR = mod_dir()
-- The "/" separator also works on Windows with io.open.
local WATCHLIST_PATH = MOD_DIR .. "/watchlist.txt"

local function read_first_line(path)
    local f = io.open(path, "r")
    if not f then return nil end
    local line = f:read("*l")
    f:close()
    return line
end

local function write_text(path, text)
    local f = io.open(path, "w")
    if not f then return false end
    f:write(text)
    f:close()
    return true
end

-- Same, but line breaks stay "\n" on Windows too (text mode writes "\r\n"):
-- for files read by the relay as they are.
local function write_raw(path, text)
    local f = io.open(path, "wb")
    if not f then return false end
    f:write(text)
    f:close()
    return true
end

-- Copy A or B. Copy A writes the time to instance_A.txt every second; if this
-- time is less than HEARTBEAT_STALE_S seconds old at start, a copy A is already
-- running and this one becomes B.
local HEARTBEAT_STALE_S = 15
local INSTANCE = "A"
do
    local beat = tonumber((read_first_line(MOD_DIR .. "/instance_A.txt") or ""):match("^%s*(%d+)"))
    if beat and os.time() - beat <= HEARTBEAT_STALE_S then INSTANCE = "B" end
end
local OTHER = (INSTANCE == "A") and "B" or "A"
local HEARTBEAT_PATH = MOD_DIR .. "/instance_" .. INSTANCE .. ".txt"
write_text(HEARTBEAT_PATH, tostring(os.time()))
local LOG_PATH = MOD_DIR .. "/research_log_" .. INSTANCE .. ".txt"

local function log(msg)
    local line = string.format("[%s] %s", os.date("%H:%M:%S"), tostring(msg))
    print(string.format("[%s %s] %s\n", MOD_NAME, INSTANCE, line))
    local f = io.open(LOG_PATH, "a")
    if f then
        f:write(line, "\n")
        f:close()
    end
end

local function safe(label, fn, ...)
    local ok, result = pcall(fn, ...)
    if not ok then
        log("ERROR (" .. label .. "): " .. tostring(result))
        return nil
    end
    return result
end

---------------------------------------------------------------------------
-- Loops on the game thread
--   UE4SS 4.0 provides LoopInGameThreadWithDelay: the callback runs directly
--   on the game thread. The old LoopAsync runs its callback on another thread,
--   at the same time as the game; likely cause of the crash of 29/11 in the
--   evening (Lua state damaged during a call to K2_GetActorLocation).
--   fn returns true to stop the loop.
---------------------------------------------------------------------------
local HAS_GAME_LOOP = type(LoopInGameThreadWithDelay) == "function" and type(CancelDelayedAction) == "function"

local HAS_FRAME_LOOP = HAS_GAME_LOOP and type(LoopInGameThreadAfterFrames) == "function"
    and EngineTickAvailable == true

local function game_loop(ms, label, fn, every_frame)
    local errors = 0
    local function run()
        local ok, res = pcall(fn)
        if not ok then
            errors = errors + 1
            if errors <= 5 then log("ERROR (" .. label .. "): " .. tostring(res)) end
            if errors == 5 then log("(next errors of " .. label .. " not shown)") end
            return false
        end
        return res == true
    end
    if HAS_GAME_LOOP then
        local handle, stopped = nil, false
        local function body()
            if stopped then return end
            if run() then
                stopped = true
                if handle then pcall(CancelDelayedAction, handle) end
            end
        end
        if every_frame and HAS_FRAME_LOOP then
            handle = LoopInGameThreadAfterFrames(1, body)   -- once per frame
        else
            handle = LoopInGameThreadWithDelay(ms, body)
        end
        return
    end
    -- Fallback for a UE4SS version without a game thread loop
    local pending, stop = false, false
    LoopAsync(ms, function()
        if stop then return true end
        if pending then return false end
        pending = true
        ExecuteInGameThread(function()
            pending = false
            if run() then stop = true end
        end)
        return false
    end)
end

local function full_name(obj)
    if obj == nil then return "<nil>" end
    local ok, valid = pcall(function() return obj:IsValid() end)
    if ok and not valid then return "<invalid>" end
    local ok2, name = pcall(function() return obj:GetFullName() end)
    if ok2 and name then return name end
    return "<no name>"
end

---------------------------------------------------------------------------
-- UE helpers
---------------------------------------------------------------------------

local UEHelpers = nil
pcall(function() UEHelpers = require("UEHelpers") end)

local function get_player_controller()
    if UEHelpers and UEHelpers.GetPlayerController then
        local ok, pc = pcall(UEHelpers.GetPlayerController)
        if ok and pc and pc:IsValid() then return pc end
    end
    local pc = FindFirstOf("PlayerController")
    if pc and pc:IsValid() then return pc end
    return nil
end

local function get_player_pawn(pc)
    if UEHelpers and UEHelpers.GetPlayer then
        local ok, pawn = pcall(UEHelpers.GetPlayer)
        if ok and pawn and pawn:IsValid() then return pawn end
    end
    if pc then
        local ok, pawn = pcall(function() return pc.Pawn end)
        if ok and pawn and pawn:IsValid() then return pawn end
    end
    return nil
end

local function class_chain(obj)
    local chain = {}
    local ok, cls = pcall(function() return obj:GetClass() end)
    local guard = 0
    while ok and cls and guard < 32 do
        local valid = pcall(function() return cls:IsValid() end) and cls:IsValid()
        if not valid then break end
        table.insert(chain, full_name(cls))
        ok, cls = pcall(function() return cls:GetSuperStruct() end)
        guard = guard + 1
    end
    return chain
end

local function actor_location(actor)
    local ok, loc = pcall(function() return actor:K2_GetActorLocation() end)
    if ok and loc then
        return string.format("X=%.0f Y=%.0f Z=%.0f", loc.X or 0, loc.Y or 0, loc.Z or 0)
    end
    return "<unknown position>"
end

---------------------------------------------------------------------------
-- F5: player snapshot
---------------------------------------------------------------------------

local function snapshot_player()
    log("===== F5: PLAYER SNAPSHOT =====")
    local pc = get_player_controller()
    log("PlayerController: " .. full_name(pc))
    if pc then
        for i, c in ipairs(class_chain(pc)) do log("  class[" .. i .. "] " .. c) end
    end
    local pawn = get_player_pawn(pc)
    log("Controlled pawn: " .. full_name(pawn))
    if pawn then
        log("  position: " .. actor_location(pawn))
        for i, c in ipairs(class_chain(pawn)) do log("  class[" .. i .. "] " .. c) end
    end
    local ok, cam = pcall(function() return pc.PlayerCameraManager end)
    if ok and cam then log("CameraManager: " .. full_name(cam)) end
    log("===== END F5 =====")
end

---------------------------------------------------------------------------
-- F6: inventory of interesting objects
---------------------------------------------------------------------------

local KEYWORDS = {
    "gregory", "freddy", "chica", "roxy", "roxanne", "monty", "gator", "sun", "moon",
    "daycare", "musicman", "dj", "staff", "vanny", "vanessa", "endo", "burntrap", "blob",
    "animatronic", "jumpscare", "scare", "death", "gameover", "caught", "kill",
    "mission", "objective", "worldstate", "activated", "save", "powerstation", "power",
    "battery", "fazwatch", "watch", "sequence", "cinematic", "cutscene",
    "interact", "pickup", "door", "elevator", "hiding", "levelstreaming",
}

local function matches_keyword(text)
    local lower = string.lower(text)
    for _, kw in ipairs(KEYWORDS) do
        if string.find(lower, kw, 1, true) then return kw end
    end
    return nil
end

local function inventory()
    log("===== F6: INVENTORY (may freeze the game for a few seconds) =====")
    local by_class = {}      -- class name -> { count, samples }
    local levels = {}        -- streaming levels
    local total = 0

    ForEachUObject(function(obj)
        total = total + 1
        local ok, cls = pcall(function() return obj:GetClass() end)
        if not ok or not cls then return end
        local cls_name = full_name(cls)
        local obj_name = full_name(obj)
        if string.find(obj_name, "Default__", 1, true) then return end

        if string.find(cls_name, "LevelStreaming", 1, true) then
            local loaded = "?"
            pcall(function() loaded = tostring(obj:IsLevelLoaded()) end)
            table.insert(levels, obj_name .. "  loaded=" .. loaded)
            return
        end

        local kw = matches_keyword(cls_name)
        if kw then
            local entry = by_class[cls_name]
            if not entry then
                entry = { count = 0, samples = {}, kw = kw }
                by_class[cls_name] = entry
            end
            entry.count = entry.count + 1
            if #entry.samples < 3 then table.insert(entry.samples, obj_name) end
        end
    end)

    log("Objects visited: " .. total)
    local names = {}
    for name in pairs(by_class) do table.insert(names, name) end
    table.sort(names)
    log("--- Classes matching the keywords: " .. #names .. " ---")
    for _, name in ipairs(names) do
        local e = by_class[name]
        log(string.format("[%s] x%d  %s", e.kw, e.count, name))
        for _, s in ipairs(e.samples) do log("      ex. " .. s) end
    end
    log("--- Streaming levels: " .. #levels .. " ---")
    table.sort(levels)
    for _, l in ipairs(levels) do log("  " .. l) end
    log("===== END F6 =====")
end

---------------------------------------------------------------------------
-- F7: tracing of the functions of watchlist.txt
---------------------------------------------------------------------------

local hooks = {}        -- { name, pre, post }
local tracing = false
local call_counts = {}

local function read_watchlist()
    local list = {}
    local f = io.open(WATCHLIST_PATH, "r")
    if not f then
        log("watchlist.txt not found: " .. WATCHLIST_PATH)
        return list
    end
    for line in f:lines() do
        local trimmed = line:gsub("^%s+", ""):gsub("%s+$", "")
        if trimmed ~= "" and not trimmed:match("^#") then table.insert(list, trimmed) end
    end
    f:close()
    return list
end

local function describe_param(p)
    local ok, v = pcall(function() return p:get() end)
    if not ok then return "?" end
    if type(v) == "userdata" or type(v) == "table" then
        local ok2, n = pcall(function() return v:GetFullName() end)
        if ok2 and n then return n end
        return "<userdata>"
    end
    return tostring(v)
end

local function start_tracing()
    local list = read_watchlist()
    log("===== F7: TRACING ON (" .. #list .. " functions) =====")
    for _, fn_name in ipairs(list) do
        local ok, pre, post = pcall(RegisterHook, fn_name, function(self, ...)
            call_counts[fn_name] = (call_counts[fn_name] or 0) + 1
            -- Limit, so that functions called every frame do not flood the log
            if call_counts[fn_name] > 50 then return end
            local args = {}
            for i, p in ipairs({ ... }) do
                if i > 4 then break end
                table.insert(args, describe_param(p))
            end
            local ctx = "?"
            pcall(function() ctx = full_name(self:get()) end)
            log(string.format("CALL %s | context=%s | args=[%s]%s", fn_name, ctx,
                table.concat(args, " ; "),
                call_counts[fn_name] == 50 and " (limit of 50 reached, next calls only counted)" or ""))
        end)
        if ok and pre then
            table.insert(hooks, { name = fn_name, pre = pre, post = post })
            log("  hook OK: " .. fn_name)
        else
            log("  hook not possible (function missing or not loaded yet): " .. fn_name)
        end
    end
    tracing = true
end

local function stop_tracing()
    for _, h in ipairs(hooks) do
        pcall(UnregisterHook, h.name, h.pre, h.post)
    end
    log("===== F7: TRACING OFF; number of calls =====")
    for name, n in pairs(call_counts) do log(string.format("  %6d  %s", n, name)) end
    hooks = {}
    call_counts = {}
    tracing = false
end

---------------------------------------------------------------------------
-- Helpers for Unreal arrays and names
---------------------------------------------------------------------------

local function to_text(v)
    if v == nil then return "nil" end
    local t = type(v)
    if t == "userdata" or t == "table" then
        local ok, s = pcall(function() return v:ToString() end)
        if ok and s then return s end
        local ok2, n = pcall(function() return v:GetFullName() end)
        if ok2 and n then return n end
        return "<" .. t .. ">"
    end
    return tostring(v)
end

-- Walks a UE4SS TArray and returns a Lua table of its elements (already "get")
local function unwrap(elem)
    local okv, v = pcall(function() return elem:get() end)
    if okv and v ~= nil then return v end
    return elem
end

-- Tries several forms: Lua table, TArray with ForEach, indexable TArray.
local function array_items(arr)
    local items = {}
    if arr == nil then return items end
    if type(arr) == "table" then
        for _, v in ipairs(arr) do table.insert(items, unwrap(v)) end
        if #items == 0 then
            for _, v in pairs(arr) do table.insert(items, unwrap(v)) end
        end
        return items
    end
    local ok = pcall(function()
        arr:ForEach(function(_, elem) table.insert(items, unwrap(elem)) end)
    end)
    if ok then return items end
    local ok2 = pcall(function()
        local n = arr:GetArrayNum()
        for i = 1, n do table.insert(items, unwrap(arr[i])) end
    end)
    if ok2 then return items end
    log("  (unreadable array: type=" .. type(arr) .. " value=" .. tostring(arr) .. ")")
    return items
end

local function call(obj, fname, ...)
    local args = { ... }
    local ok, res = pcall(function() return obj[fname](obj, table.unpack(args)) end)
    if ok then return res end
    return nil, res
end

---------------------------------------------------------------------------
-- F4: progress report
---------------------------------------------------------------------------

local function progression_report()
    log("===== F4: PROGRESS REPORT =====")

    local ws = FindFirstOf("WorldStateSystem")
    if ws and ws:IsValid() then
        log("WorldStateSystem: " .. full_name(ws))
        for _, f in ipairs({ "CanCallFreddy", "CanEnterExitFreddy", "IsPlayerInFreddy", "IsFreddySick",
                              "GetWorldState", "GetCurrentDeathCount" }) do
            local v, err = call(ws, f)
            log(string.format("  %-22s = %s", f, err and ("ERROR " .. tostring(err)) or to_text(v)))
        end
        local activables = array_items(call(ws, "GetAllCurrentActivables"))
        log("  Current activated objects: " .. #activables)
        for i, a in ipairs(activables) do
            local name = to_text(a)
            local activated = call(ws, "IsActivated", a)
            log(string.format("    [%d] %s  active=%s", i, name, to_text(activated)))
        end
    else
        log("WorldStateSystem not found")
    end

    local ms = FindFirstOf("FNAFMissionSystem")
    if ms and ms:IsValid() then
        log("FNAFMissionSystem: " .. full_name(ms))
        local names = array_items(call(ms, "GetAllMissionNames"))
        log("  All missions: " .. #names)
        for i, n in ipairs(names) do log(string.format("    [%d] %s", i, to_text(n))) end
        for _, getter in ipairs({ "GetActiveMissions", "GetCompletedMissions" }) do
            local list = array_items(call(ms, getter))
            log("  " .. getter .. ": " .. #list)
            for i, s in ipairs(list) do
                local name, status, info = "?", "?", "?"
                pcall(function() name = to_text(s.Name) end)
                pcall(function() status = to_text(s.Status) end)
                pcall(function() info = to_text(s.InfoState) end)
                log(string.format("    [%d] %s  Status=%s  InfoState=%s", i, name, status, info))
            end
        end
    else
        log("FNAFMissionSystem not found")
    end
    log("===== END F4 =====")
end

---------------------------------------------------------------------------
-- F3: jumpscare test (spike T4)
---------------------------------------------------------------------------

local function distance(a, b)
    local la, lb = a:K2_GetActorLocation(), b:K2_GetActorLocation()
    local dx, dy, dz = la.X - lb.X, la.Y - lb.Y, la.Z - lb.Z
    return math.sqrt(dx * dx + dy * dy + dz * dz)
end

local function screamer_test(manual)
    log(manual and "===== F2: JUMPSCARE TEST (MANUAL REPLAY) =====" or "===== F3: JUMPSCARE TEST =====")
    local greg = FindFirstOf("Gregory_C")
    if not greg or not greg:IsValid() then
        log("Gregory_C not found: test cancelled")
        return
    end
    local seekers = FindAllOf("AISeeker_C") or {}
    local best, best_d = nil, math.huge
    for _, s in ipairs(seekers) do
        local ok, d = pcall(distance, greg, s)
        if ok and s:IsValid() and d < best_d then best, best_d = s, d end
    end
    if not best then
        log("No seeker animatronic loaded (Chica, Roxy, Monty): go to an area where one patrols, then try F3 again")
        return
    end
    local type_name = "?"
    pcall(function() type_name = to_text(best.AITypeName) end)
    log(string.format("Chosen animatronic: %s (type %s) at %.0f units", full_name(best), type_name, best_d))

    local loc_comp, audio, shake = nil, nil, 1.0
    pcall(function() loc_comp = best.JumpscareLocation end)
    pcall(function() audio = best.JumpscareAudio end)
    pcall(function() shake = best.JumpscareCamShake end)
    log("  JumpscareLocation=" .. full_name(loc_comp) .. "  JumpscareAudio=" .. full_name(audio) ..
        "  CamShake=" .. tostring(shake))

    local montage = nil
    pcall(function() montage = best.jumpscareMontage end)
    log("  jumpscareMontage=" .. full_name(montage))

    if manual then
        -- Manual replay (what co-op will do for the other players):
        -- 1) attack animation of the animatronic, 2) player side with Gregory_C:LethalJumpscare
        local okm, errm = pcall(function()
            local none = nil
            pcall(function() none = FName("None") end)
            if none then best:PlayAnimMontage(montage, 1.0, none) else best:PlayAnimMontage(montage, 1.0) end
        end)
        log("  Manual 1/2 PlayAnimMontage: " .. (okm and "OK" or ("failed " .. tostring(errm))))
        local okl, errl = pcall(function() greg:LethalJumpscare(loc_comp, audio, false, shake or 1.0, best) end)
        log("  Manual 2/2 Gregory_C:LethalJumpscare: " .. (okl and "OK" or ("failed " .. tostring(errl))))
        return
    end

    -- Method 1: the animatronic plays its own jumpscare on Gregory
    local ok, err = pcall(function() best:Jumpscare(greg) end)
    if ok then
        log("  Method 1 (AISeeker_C:Jumpscare on Gregory): call done")
        return
    end
    log("  Method 1 failed: " .. tostring(err))

    -- Method 2: jumpscare forced by the animatronic
    local ok2, err2 = pcall(function() best:ForceJumpscarePlayer() end)
    if ok2 then
        log("  Method 2 (AISeeker_C:ForceJumpscarePlayer): call done")
        return
    end
    log("  Method 2 failed: " .. tostring(err2))
end

---------------------------------------------------------------------------
-- F1: test T3, puppet (brain stopped, then moves driven by the mod)
--   1st press: brain stopped (Behavior Tree stopped)
--   2nd press: the animatronic follows Gregory at 4 m, driven by the mod
--   3rd press: the brain is given back, normal behaviour
---------------------------------------------------------------------------

local puppet = { stage = 0, seeker = nil, ctrl = nil, brain = nil, following = false, moves = 0,
                 trigger = nil, trigger_prev = nil }

local function nearest_seeker(greg)
    local best, best_d = nil, math.huge
    for _, s in ipairs(FindAllOf("AISeeker_C") or {}) do
        local ok, d = pcall(distance, greg, s)
        if ok and s:IsValid() and d < best_d then best, best_d = s, d end
    end
    return best, best_d
end

local function brain_running()
    local v = call(puppet.brain, "IsRunning")
    return to_text(v)
end

local function null_class()
    local obj = nil
    pcall(function() obj = CreateInvalidObject() end)
    return obj
end

local function move_to_player(greg)
    local ctrl = puppet.ctrl
    local ok, res = pcall(function() return ctrl:MoveToActor(greg, 400.0, true, true, false, nil, true) end)
    if not ok then
        ok, res = pcall(function() return ctrl:MoveToActor(greg, 400.0, true, true, false, null_class(), true) end)
    end
    puppet.moves = puppet.moves + 1
    if puppet.moves <= 3 or not ok then
        log(string.format("  MoveToActor #%d: %s", puppet.moves, ok and ("result=" .. to_text(res)) or ("failed " .. tostring(res))))
    end
    return ok
end

local function puppet_step()
    local greg = FindFirstOf("Gregory_C")
    if not greg or not greg:IsValid() then
        log("F1: Gregory_C not found")
        return
    end

    if puppet.stage == 0 then
        log("===== F1 (1/3): BRAIN STOPPED =====")
        local seeker, d = nearest_seeker(greg)
        if not seeker then
            log("No seeker animatronic loaded: go near Chica, then try F1 again")
            return
        end
        local ctrl = nil
        pcall(function() ctrl = seeker:GetController() end)
        if not ctrl or not ctrl:IsValid() then pcall(function() ctrl = seeker.AIController end) end
        if not ctrl or not ctrl:IsValid() then
            log("AI controller not found for " .. full_name(seeker))
            return
        end
        local brain = nil
        pcall(function() brain = ctrl.BrainComponent end)
        puppet.seeker, puppet.ctrl, puppet.brain = seeker, ctrl, brain
        log(string.format("Animatronic: %s at %.0f units", full_name(seeker), d))
        log("Controller: " .. full_name(ctrl))
        log("BrainComponent: " .. full_name(brain) .. "  running before=" .. brain_running())
        local ok, err = pcall(function() brain:StopLogic("SBCoop T3") end)
        log("  StopLogic: " .. (ok and "OK" or ("failed " .. tostring(err))))
        local ok2, err2 = pcall(function() ctrl:StopMovement() end)
        log("  StopMovement: " .. (ok2 and "OK" or ("failed " .. tostring(err2))))
        log("  running after=" .. brain_running())

        -- Capture zone: it kills on contact even with the brain stopped (seen on 29/11)
        local trig = nil
        pcall(function() trig = seeker.PlayerCaptureTrigger end)
        puppet.trigger, puppet.trigger_prev = trig, nil
        if trig and trig:IsValid() then
            pcall(function() puppet.trigger_prev = trig:GetCollisionEnabled() end)
            local ok3, err3 = pcall(function()
                trig:SetCollisionEnabled(0)          -- NoCollision
                trig:SetGenerateOverlapEvents(false)
            end)
            log("  Capture zone " .. full_name(trig) .. " turned off: " ..
                (ok3 and "OK" or ("failed " .. tostring(err3))) ..
                "  (state before=" .. to_text(puppet.trigger_prev) .. ")")
        else
            log("  Capture zone not found")
        end
        puppet.stage = 1

    elseif puppet.stage == 1 then
        log("===== F1 (2/3): FOLLOW ME, DRIVEN BY THE MOD =====")
        puppet.following, puppet.moves = true, 0
        move_to_player(greg)
        game_loop(500, "F1 follow", function()
            if not puppet.following then return true end
            if puppet.ctrl and puppet.ctrl:IsValid() then
                local g = FindFirstOf("Gregory_C")
                if g and g:IsValid() then move_to_player(g) end
            end
            return false
        end)
        puppet.stage = 2

    else
        log("===== F1 (3/3): BRAIN GIVEN BACK =====")
        puppet.following = false
        log(string.format("  move orders sent: %d", puppet.moves))
        pcall(function() puppet.ctrl:StopMovement() end)
        local ok, err = pcall(function() puppet.brain:RestartLogic() end)
        log("  RestartLogic: " .. (ok and "OK" or ("failed " .. tostring(err))))
        log("  running after=" .. brain_running())
        if puppet.trigger and puppet.trigger:IsValid() then
            local prev = tonumber(puppet.trigger_prev) or 1   -- QueryOnly by default
            local ok4, err4 = pcall(function()
                puppet.trigger:SetCollisionEnabled(prev)
                puppet.trigger:SetGenerateOverlapEvents(true)
            end)
            log("  Capture zone restored (" .. tostring(prev) .. "): " .. (ok4 and "OK" or ("failed " .. tostring(err4))))
        end
        puppet.stage = 0
    end
end

---------------------------------------------------------------------------
-- F2: test T1, second Freddy (real Freddy_C class) turned into a puppet
--   1st press: a second Freddy appears 3 m in front of Gregory
--   2nd press: brain stopped, it follows Gregory, driven by the mod
--   3rd press: the second Freddy is removed
---------------------------------------------------------------------------

local FREDDY_CLASS = "/Game/Blueprints/Player/Freddy.Freddy_C"
local clone = { stage = 0, actor = nil, ctrl = nil, brain = nil, following = false, moves = 0 }

local function freddy_report(tag)
    local ws = FindFirstOf("WorldStateSystem")
    local fp = nil
    if ws then fp = call(ws, "GetFreddyPawn") end
    local all = FindAllOf("Freddy_C") or {}
    log(string.format("  [%s] Freddy_C present: %d; GetFreddyPawn = %s", tag, #all, full_name(fp)))
    for i, f in ipairs(all) do
        local c = nil
        pcall(function() c = f:GetController() end)
        log(string.format("      Freddy %d: %s; controller = %s", i, full_name(f), full_name(c)))
    end
end

local function clone_follow(greg)
    local ok, res = pcall(function() return clone.ctrl:MoveToActor(greg, 300.0, true, true, false, nil, true) end)
    if not ok then
        ok, res = pcall(function() return clone.ctrl:MoveToActor(greg, 300.0, true, true, false, null_class(), true) end)
    end
    clone.moves = clone.moves + 1
    if clone.moves <= 3 or not ok then
        log(string.format("  MoveToActor #%d: %s", clone.moves, ok and ("result=" .. to_text(res)) or ("failed " .. tostring(res))))
    end
end

-- Spy window: temporary hooks for a few seconds around the spawn
local SPY_FUNCTIONS = {
    "/Game/Blueprints/Player/Freddy.Freddy_C:ReceiveBeginPlay",
    "/Game/Blueprints/Player/FirstPersonCharacter.FirstPersonCharacter_C:ReceiveBeginPlay",
    "/Game/Blueprints/Player/Freddy.Freddy_C:Disable",
    "/Game/Blueprints/Player/Freddy.Freddy_C:Hide",
    "/Script/Engine.Actor:K2_DestroyActor",
    "/Script/Engine.Actor:SetActorHiddenInGame",
    "/Script/Engine.Actor:K2_TeleportTo",
    "/Script/Engine.Actor:K2_SetActorLocation",
    "/Script/Engine.Controller:UnPossess",
    "/Script/Engine.Pawn:DetachFromControllerPendingDestroy",
    "/Script/Engine.GameplayStatics:GetAllActorsOfClass",
    "/Script/Engine.GameplayStatics:GetActorOfClass",
    "/Script/fnaf9.WorldStateSystem:GetFreddyPawn",
    "/Script/fnaf9.WorldStateSystem:SetPlayerInFreddy",
    "/Script/fnaf9.WorldStateSystem:SetFreddySick",
}
local spy = { hooks = {}, active = false, count = 0 }

local function spy_start()
    spy.hooks, spy.active, spy.count = {}, true, 0
    local ok_n = 0
    for _, fn_name in ipairs(SPY_FUNCTIONS) do
        local ok, pre, post = pcall(RegisterHook, fn_name, function(self, ...)
            if not spy.active then return end
            spy.count = spy.count + 1
            if spy.count > 200 then return end
            local args = {}
            for i, p in ipairs({ ... }) do
                if i > 3 then break end
                table.insert(args, describe_param(p))
            end
            local ctx = "?"
            pcall(function() ctx = full_name(self:get()) end)
            log(string.format("  SPY #%d %s | context=%s | args=[%s]", spy.count, fn_name, ctx, table.concat(args, " ; ")))
        end)
        if ok and pre then
            table.insert(spy.hooks, { name = fn_name, pre = pre, post = post })
            ok_n = ok_n + 1
        else
            log("  spy not possible on " .. fn_name)
        end
    end
    log(string.format("  Spying on %d functions", ok_n))
end

local function spy_stop()
    spy.active = false
    for _, h in ipairs(spy.hooks) do pcall(UnregisterHook, h.name, h.pre, h.post) end
    log(string.format("  Spying over: %d calls seen", spy.count))
    spy.hooks = {}
end

local function clone_step()
    local greg = FindFirstOf("Gregory_C")
    if not greg or not greg:IsValid() then
        log("F2: Gregory_C not found")
        return
    end

    if clone.stage == 0 then
        log("===== F2 (1/3): SPAWN OF A SECOND FREDDY =====")
        freddy_report("before")
        local cls = StaticFindObject(FREDDY_CLASS)
        local gs = StaticFindObject("/Script/Engine.Default__GameplayStatics")
        if not cls or not cls:IsValid() or not gs or not gs:IsValid() then
            log("  Freddy_C class or GameplayStatics not found")
            return
        end
        local loc = greg:K2_GetActorLocation()
        local fwd = { X = 1, Y = 0, Z = 0 }
        pcall(function() fwd = greg:GetActorForwardVector() end)
        local pos = { X = loc.X + fwd.X * 300, Y = loc.Y + fwd.Y * 300, Z = loc.Z + 50 }
        local t = { Rotation = { X = 0, Y = 0, Z = 0, W = 1 }, Translation = pos, Scale3D = { X = 1, Y = 1, Z = 1 } }

        local original = nil
        pcall(function() original = FindFirstOf("Freddy_C") end)
        log("  Original Freddy: " .. full_name(original))
        spy_start()

        local actor, err = nil, nil
        -- 2 = AdjustIfPossibleButAlwaysSpawn
        local ok = pcall(function() actor = gs:BeginDeferredActorSpawnFromClass(greg, cls, t, 2, nil) end)
        if not ok or not actor or not actor:IsValid() then
            ok, err = pcall(function() actor = gs:BeginDeferredActorSpawnFromClass(greg, cls, t, 2, null_class()) end)
        end
        if not actor or not actor:IsValid() then
            log("  Spawn failed: " .. tostring(err))
            spy_stop()
            return
        end
        log("  --- before FinishSpawningActor (BeginPlay of the copy) ---")
        local ok2, err2 = pcall(function() gs:FinishSpawningActor(actor, t) end)
        log("  --- after FinishSpawningActor ---")
        log("  Spawn: OK; FinishSpawningActor: " .. (ok2 and "OK" or ("failed " .. tostring(err2))))
        local orig_ok = false
        pcall(function() orig_ok = original:IsValid() end)
        log("  Original Freddy still valid right after: " .. tostring(orig_ok))
        -- The spy stays on for 3 seconds to catch delayed logic (delays, timers)
        local ticks = 0
        game_loop(500, "spy", function()
            ticks = ticks + 1
            if ticks < 6 then return false end
            local still = false
            pcall(function() still = original:IsValid() end)
            log("  Original Freddy still valid after 3 s: " .. tostring(still))
            spy_stop()
            return true
        end)
        clone.actor = actor
        local okd, d = pcall(distance, greg, actor)
        log(string.format("  New Freddy: %s at %s units from Gregory", full_name(actor), okd and string.format("%.0f", d) or "?"))
        local ctrl = nil
        pcall(function() ctrl = actor:GetController() end)
        clone.ctrl = ctrl
        log("  Automatic controller of the new Freddy: " .. full_name(ctrl))
        freddy_report("after")
        clone.stage = 1

    elseif clone.stage == 1 then
        log("===== F2 (2/3): THE SECOND FREDDY BECOMES A PUPPET =====")
        local actor = clone.actor
        if not actor or not actor:IsValid() then
            log("  The second Freddy no longer exists")
            clone.stage = 0
            return
        end
        if not clone.ctrl or not clone.ctrl:IsValid() then
            local ok, err = pcall(function() actor:SpawnDefaultController() end)
            log("  SpawnDefaultController: " .. (ok and "OK" or ("failed " .. tostring(err))))
            pcall(function() clone.ctrl = actor:GetController() end)
            log("  Controller: " .. full_name(clone.ctrl))
        end
        if not clone.ctrl or not clone.ctrl:IsValid() then
            log("  No controller: it cannot be driven")
            return
        end
        pcall(function() clone.brain = clone.ctrl.BrainComponent end)
        if clone.brain and clone.brain:IsValid() then
            local ok, err = pcall(function() clone.brain:StopLogic("SBCoop T1") end)
            log("  StopLogic: " .. (ok and "OK" or ("failed " .. tostring(err))))
        else
            log("  No BrainComponent (no Behavior Tree running)")
        end
        clone.following, clone.moves = true, 0
        clone_follow(greg)
        game_loop(500, "clone follow", function()
            if not clone.following then return true end
            if clone.ctrl and clone.ctrl:IsValid() then
                local g = FindFirstOf("Gregory_C")
                if g and g:IsValid() then clone_follow(g) end
            end
            return false
        end)
        clone.stage = 2

    else
        log("===== F2 (3/3): REMOVAL OF THE SECOND FREDDY =====")
        clone.following = false
        log(string.format("  move orders sent: %d", clone.moves))
        if clone.ctrl and clone.ctrl:IsValid() then
            pcall(function() clone.ctrl:StopMovement() end)
        end
        if clone.actor and clone.actor:IsValid() then
            local ok, err = pcall(function() clone.actor:K2_DestroyActor() end)
            log("  Freddy removed: " .. (ok and "OK" or ("failed " .. tostring(err))))
        end
        if clone.ctrl and clone.ctrl:IsValid() then
            local ok, err = pcall(function() clone.ctrl:K2_DestroyActor() end)
            log("  Its controller removed: " .. (ok and "OK" or ("failed " .. tostring(err))))
        end
        clone.actor, clone.ctrl, clone.brain = nil, nil, nil
        freddy_report("after removal")
        clone.stage = 0
    end
end

---------------------------------------------------------------------------
-- F8: markers
---------------------------------------------------------------------------

local marker = 0
local function drop_marker()
    marker = marker + 1
    log(string.format("##### MARKER %d (copy %s) #####", marker, INSTANCE))
end

---------------------------------------------------------------------------
-- Bridge between two copies of the game (test T2 on one PC)
--   Each copy writes the position of its player to bridge_A.txt or
--   bridge_B.txt, 20 times per second, and reads the file of the other one.
--   With the network relay, the relay reads this file and writes net_in_<X>.txt.
--   F11 turns on puppet mode: the nearest seeker animatronic (or else a staff
--   bot) becomes the puppet of the player in the other window (brain stopped,
--   capture zone off, MoveToLocation towards the received position). If there
--   is none, the mod waits until one appears.
--   Test T5: the puppet gets a streaming viewpoint (F12 to add or remove it).
--   Every 5 s, the log notes the FPS, the loaded areas of the world
--   (UWorld.StreamingLevels) and those just loaded or unloaded, with the
--   position of the puppet.
--   F11 again: mode off, everything is given back.
---------------------------------------------------------------------------

local BRIDGE_PERIOD_MS = 50       -- send and read: 20 times per second
local BRIDGE_DRIVE_EVERY = 2      -- move order: 1 loop out of 2 (5 per second)
local BRIDGE_STALE_S = 3          -- no new position for 3 s: reception lost
local BRIDGE_TELEPORT_DIST = 1500 -- beyond this, the puppet is teleported
local BRIDGE_ARRIVED_DIST = 60    -- below this, no move order
local BRIDGE_SEARCH_EVERY_S = 2   -- F11 mode without a puppet: search every 2 s
local BRIDGE_FALL_DIST = 1000     -- puppet 10 m below its target: it is falling
local BRIDGE_STUCK_MIN_DIST = 300 -- more than 3 m away...
local BRIDGE_STUCK_PROGRESS = 50  -- ...without getting at least 0.5 m closer...
local BRIDGE_STUCK_S = 4          -- ...for 4 s: the puppet is stuck, teleport
-- Test T5: the puppet carries a streaming viewpoint (LevelStreamViewpoint),
-- like Gregory and Freddy, so that the game loads the area around it.
local BRIDGE_ADD_VIEWPOINT = true
local VIEWPOINT_CLASS = "/Script/fnaf9.LevelStreamViewpoint"
local BRIDGE_OUT = MOD_DIR .. "/bridge_" .. INSTANCE .. ".txt"
local BRIDGE_IN = MOD_DIR .. "/bridge_" .. OTHER .. ".txt"
-- Reading the other copy's file directly (two copies on one PC without the
-- relay) is for development tests only: it is on when the file direct_mode.txt
-- exists in the mod folder. Otherwise players only see each other once they
-- are in the same relay session.
local DIRECT_MODE = false
do
    local f = io.open(MOD_DIR .. "/direct_mode.txt", "r")
    if f then
        f:close()
        DIRECT_MODE = true
    end
end
-- Network relay (the launcher): when it runs for this copy, it writes
-- relais_<X>.txt every second and puts the positions of the remote players in
-- net_in_<X>.txt ("P<number> <bridge line>"). The mod then reads them instead
-- of the file of the other copy.
local RELAY_BEAT = MOD_DIR .. "/relais_" .. INSTANCE .. ".txt"
local NET_IN = MOD_DIR .. "/net_in_" .. INSTANCE .. ".txt"
local RELAY_STALE_S = 3

local bridge = {
    pending = false, ticks = 0, errors = 0, seq = 0,
    pc = nil, last_pc_search = -1, last_beat = -1,
    -- reception
    remote = nil, remote_seq = -1, remote_seq_time = -1, receiving = false,
    got = 0, unreadable = 0,
    -- F11 mode and puppet
    mode = false, last_search = -1, waiting_logged = false,
    active = false, seeker = nil, ctrl = nil, brain = nil, trigger = nil, trigger_prev = nil,
    vp = nil, moves = 0, teleports = 0, falls = 0, last_dist = nil, last_dz = nil,
    last_stats = -1, stats_got = 0, stats_bad = 0,
    -- T5 measures
    fps_sum = 0, fps_n = 0,
    viewpoint_on = BRIDGE_ADD_VIEWPOINT, levels = nil, vp_names_key = nil,
    stuck_ref_d = nil, stuck_since = 0, stucks = 0,
    freddy = nil, last_freddy_search = -1,
    relay = false, last_relay_check = -1,
    -- once the relay has run in this game session, the other copy's file is no
    -- longer read: stopping the relay must remove the other players.
    relay_seen = false,
    -- remote players: key = player number ("2", "3", "4") with the relay, or
    -- letter of the other copy without the relay. bridge.remote and
    -- bridge.receiving sum up the first of them (F11 mode).
    remotes = {}, too_many_logged = false,
}

-- Up to 4 players: 3 remote players at most
local MAX_REMOTES = 3
local REMOTE_GONE_S = 2     -- missing from the relay for 2 s: the player left
local REMOTE_SILENT_S = 10  -- no new position for 10 s: same

local function is_valid(obj)
    if obj == nil then return false end
    local ok, v = pcall(function() return obj:IsValid() end)
    return ok and v == true
end

-- Locally controlled pawn (Gregory, or Freddy when inside him).
-- The PlayerController is kept: it is searched again at most once per
-- second, when it is no longer valid (level reload).
local function bridge_pawn()
    local pc = bridge.pc
    if not is_valid(pc) then
        local now = os.time()
        if now == bridge.last_pc_search then return nil end
        bridge.last_pc_search = now
        pc = get_player_controller()
        bridge.pc = pc
        if not pc then return nil end
    end
    local pawn = nil
    pcall(function() pawn = pc.Pawn end)
    if is_valid(pawn) then return pawn end
    return nil
end

-- Format of a bridge line (18 fields separated by spaces, v0.6.3):
--   seq  G|C|F  x y z yaw half-height vx vy sprint  (then 8 fields for Freddy)
-- x y z: centre of the capsule of the local pawn; G = on foot, C = crouched, F = in Freddy;
-- Freddy block: your Freddy, or "- - - - - - - -" when he does not exist.
local function capsule_half(actor)
    local h = 0
    pcall(function() h = actor.CapsuleComponent:GetScaledCapsuleHalfHeight() end)
    return tonumber(h) or 0
end

local function local_freddy()
    if is_valid(bridge.freddy) then return bridge.freddy end
    local now = os.time()
    if now == bridge.last_freddy_search then return nil end
    bridge.last_freddy_search = now
    local f = nil
    local ws = FindFirstOf("WorldStateSystem")
    if ws then f = call(ws, "GetFreddyPawn") end
    if not is_valid(f) then f = FindFirstOf("Freddy_C") end
    if is_valid(f) then
        bridge.freddy = f
        return f
    end
    bridge.freddy = nil
    return nil
end

local function is_freddy(actor)
    return string.sub(full_name(actor), 1, 9) == "Freddy_C "
end

-- Sprint: variable IsSprinting of FirstPersonCharacter_C (parent of Gregory
-- and Freddy), found in the dump of 29/11
local function is_sprinting(actor)
    local sp = false
    pcall(function() sp = (actor.IsSprinting == true) end)
    return sp
end

-- Block of 8 fields: x y z yaw half-height vx vy sprint(0/1)
local function pose_fields(actor)
    local ok, loc = pcall(function() return actor:K2_GetActorLocation() end)
    if not ok or not loc then return nil end
    local yaw = 0
    pcall(function() yaw = actor:K2_GetActorRotation().Yaw or 0 end)
    local vx, vy = 0, 0
    pcall(function()
        local v = actor:GetVelocity()
        vx, vy = v.X or 0, v.Y or 0
    end)
    return string.format("%.1f %.1f %.1f %.1f %.1f %.1f %.1f %d", loc.X or 0, loc.Y or 0, loc.Z or 0, yaw,
        capsule_half(actor), vx, vy, is_sprinting(actor) and 1 or 0)
end

-- Standard Unreal crouch (ACharacter.bIsCrouched), otherwise the variable
-- IsCrouched of FirstPersonCharacter_C (both exist in the dump of 29/11)
local function is_crouched(pawn)
    local c = false
    pcall(function() c = (pawn.bIsCrouched == true) end)
    if not c then pcall(function() c = (pawn.IsCrouched == true) end) end
    return c
end

local function bridge_send(pawn)
    local me = pose_fields(pawn)
    if not me then return end
    local kind = "G"
    if is_freddy(pawn) then kind = "F" elseif is_crouched(pawn) then kind = "C" end
    local fr = "- - - - - - - -"
    local f = (kind == "F") and pawn or local_freddy()
    if f then fr = pose_fields(f) or fr end
    bridge.seq = bridge.seq + 1
    write_text(BRIDGE_OUT, string.format("%d %s %s %s\n", bridge.seq, kind, me, fr))
end

local function read_all(path)
    local f = io.open(path, "r")
    if not f then return nil end
    local data = f:read("*a")
    f:close()
    return data
end

local function parse_block(t, i)
    local v = {}
    for k = 0, 7 do v[k + 1] = tonumber(t[i + k]) end
    for k = 1, 8 do if v[k] == nil then return nil end end
    return { X = v[1], Y = v[2], Z = v[3], Yaw = v[4], H = v[5], VX = v[6], VY = v[7], Run = (v[8] == 1) }
end

local function parse_bridge_line(data)
    if not data or data:sub(-1) ~= "\n" then return nil end   -- incomplete line
    local t = {}
    for tok in data:gmatch("%S+") do t[#t + 1] = tok end
    if #t ~= 18 then return nil end
    local seq, kind = tonumber(t[1]), t[2]
    if not seq or (kind ~= "G" and kind ~= "C" and kind ~= "F") then return nil end
    local r = parse_block(t, 3)
    if not r then return nil end
    r.Kind = kind
    r.F = parse_block(t, 11)   -- nil if "- - - - - - - -"
    return seq, r
end

-- Real game clock (seconds), for the age of positions and interpolation
local GS_DEFAULT = nil
local function now_real()
    if not GS_DEFAULT then GS_DEFAULT = StaticFindObject("/Script/Engine.Default__GameplayStatics") end
    local t = nil
    local ctx = bridge.pc
    if GS_DEFAULT and is_valid(ctx) then pcall(function() t = GS_DEFAULT:GetRealTimeSeconds(ctx) end) end
    if type(t) == "number" then return t end
    return os.clock()
end

local function kind_text(r)
    return r.Kind == "F" and "in Freddy" or (r.Kind == "C" and "crouched" or "on foot")
end

-- Record of a remote player, made at its first line
local function remote_get(key, now)
    local rm = bridge.remotes[key]
    if rm then return rm end
    local n = 0
    for _ in pairs(bridge.remotes) do n = n + 1 end
    if n >= MAX_REMOTES then
        if not bridge.too_many_logged then
            bridge.too_many_logged = true
            log("BRIDGE: more than " .. MAX_REMOTES .. " remote players, player " .. key .. " is ignored")
        end
        return nil
    end
    rm = { key = key, seq = -1, seq_time = now, receiving = false, ever = false, r = nil, absent_since = nil }
    if bridge.relay then
        rm.name, rm.de = "player " .. key, "of player " .. key
        log("BRIDGE: positions of remote player " .. key .. " received through the relay")
    else
        rm.name, rm.de = "copy " .. key, "of copy " .. key
    end
    bridge.remotes[key] = rm
    return rm
end

-- One bridge line for the remote player <key>
local function remote_feed(key, data, now)
    local rm = remote_get(key, now)
    if not rm then return end
    rm.absent_since = nil
    local seq, r = parse_bridge_line(data)
    if not seq then
        -- line being written: try again next loop
        bridge.unreadable = bridge.unreadable + 1
        bridge.stats_bad = bridge.stats_bad + 1
        return
    end
    if seq == rm.seq then return end
    local first = (rm.seq == -1)
    rm.seq, rm.seq_time = seq, now
    r.T = now_real()
    if r.F then r.F.T = r.T end
    rm.r = r
    -- The very first read may come from an old file: wait until the number
    -- changes before treating this player as sending.
    if first then return end
    bridge.got = bridge.got + 1
    bridge.stats_got = bridge.stats_got + 1
    if not rm.receiving then
        rm.receiving, rm.ever = true, true
        log(string.format("BRIDGE: positions %s received (X=%.0f Y=%.0f Z=%.0f, %s, Freddy %s)",
            rm.de, r.X, r.Y, r.Z, kind_text(r), r.F and "known" or "unknown"))
    end
end

-- Silences and departures, then summary of the first remote player (F11 mode)
local function remotes_expire(now, present)
    for key, rm in pairs(bridge.remotes) do
        if not present[key] then rm.absent_since = rm.absent_since or now end
        if rm.receiving and now - rm.seq_time >= BRIDGE_STALE_S then
            rm.receiving = false
            log(string.format("BRIDGE: no new position %s for %d s " ..
                "(game paused, loading or closed?)", rm.de, BRIDGE_STALE_S))
        end
        if (rm.absent_since and now - rm.absent_since >= REMOTE_GONE_S) or now - rm.seq_time >= REMOTE_SILENT_S then
            bridge.remotes[key] = nil
            if rm.ever then log("BRIDGE: " .. rm.name .. " left") end
        end
    end
    local best = nil
    for key, rm in pairs(bridge.remotes) do
        if rm.r then
            if best == nil or (rm.receiving and not best.receiving)
                or (rm.receiving == best.receiving and key < best.key) then
                best = rm
            end
        end
    end
    bridge.remote = best and best.r or nil
    bridge.receiving = best ~= nil and best.receiving
    bridge.remote_seq_time = best and best.seq_time or -1
end

local function bridge_receive(now)
    -- Source of the positions: network relay if it runs, otherwise the other copy
    if now ~= bridge.last_relay_check then
        bridge.last_relay_check = now
        local bt, brole = (read_first_line(RELAY_BEAT) or ""):match("^%s*(%d+)%s*(%a*)")
        local beat = tonumber(bt)
        local on = beat ~= nil and math.abs(now - beat) <= RELAY_STALE_S
        -- "hote", "client" or "solo", written by the relay (see the launcher)
        bridge.role = on and brole or nil
        if on ~= bridge.relay then
            bridge.relay = on
            bridge.remotes, bridge.too_many_logged = {}, false
            if on then
                bridge.relay_seen = true
                log("BRIDGE: network relay found, positions come from the network (net_in_" .. INSTANCE .. ".txt)")
            else
                log("BRIDGE: no network relay any more: the other players are removed until it runs again")
            end
        end
    end
    local present = {}
    if bridge.relay then
        -- one line "P<number> <bridge line>" per remote player; a last line without
        -- line break is being written and waits for the next loop
        local all = read_all(NET_IN) or ""
        for line in all:gmatch("([^\n]*)\n") do
            local pid, rest = line:match("^P(%d+) (.*)$")
            if pid then
                present[pid] = true
                remote_feed(pid, rest .. "\n", now)
            elseif line ~= "" then
                bridge.unreadable = bridge.unreadable + 1
                bridge.stats_bad = bridge.stats_bad + 1
            end
        end
    elseif DIRECT_MODE and not bridge.relay_seen then
        -- development tests, two copies on one PC without the relay
        local data = read_all(BRIDGE_IN)
        if data ~= nil then
            present[OTHER] = true
            remote_feed(OTHER, data, now)
        end
    end
    remotes_expire(now, present)
end

-- Nearest candidate: seeker animatronic first (Chica, Roxy, Monty),
-- otherwise a staff bot (Chica sometimes appears only when a bot calls her).
local function nearest_of(class_name, from)
    local best, best_d = nil, math.huge
    for _, a in ipairs(FindAllOf(class_name) or {}) do
        local ok, d = pcall(distance, from, a)
        if ok and is_valid(a) and d < best_d then best, best_d = a, d end
    end
    return best, best_d
end

local function find_candidate(me)
    local a, d = nearest_of("AISeeker_C", me)
    if a then return a, d, "animatronic" end
    a, d = nearest_of("StaffBotBase_C", me)
    if a then return a, d, "staff bot" end
    return nil
end

local function viewpoint_report(label, vp)
    if not is_valid(vp) then
        log("  " .. label .. ": no streaming viewpoint")
        return
    end
    local names = call(vp, "GetStreamingLevelNames")
    local n = #array_items(names)
    local en, active = "?", "?"
    pcall(function() en = to_text(vp.bStreamingEnable) end)
    pcall(function() active = to_text(vp.bEnableStreamOnActivePawn) end)
    log(string.format("  %s: active=%s, only for controlled pawn=%s, levels asked=%d, all loaded=%s",
        label, en, active, n, to_text(call(vp, "AllLevelsLoaded"))))
end

local function viewpoint_add(actor)
    local cls = StaticFindObject(VIEWPOINT_CLASS)
    if not is_valid(cls) then
        log("  T5: class " .. VIEWPOINT_CLASS .. " not found")
        return nil
    end
    local t = { Rotation = { X = 0, Y = 0, Z = 0, W = 1 }, Translation = { X = 0, Y = 0, Z = 0 },
                Scale3D = { X = 1, Y = 1, Z = 1 } }
    -- AddComponentByClass(Class, bManualAttachment, RelativeTransform, bDeferredFinish)
    -- Order checked in the dump of 29/11 (offsets 0, 8, 0x10, 0x40).
    local ok, comp = pcall(function() return actor:AddComponentByClass(cls, false, t, false) end)
    if not ok or not is_valid(comp) then
        log("  T5: AddComponentByClass failed: " .. tostring(comp))
        return nil
    end
    pcall(function() comp.bEnableStreamOnActivePawn = false end)
    pcall(function() comp.bStreamingEnable = true end)
    local ok2, err2 = pcall(function() comp:SetStreamingEnable(true) end)
    log("  T5: streaming viewpoint added to the puppet: " ..
        (ok2 and "OK" or ("SetStreamingEnable failed " .. tostring(err2))))
    return comp
end

local function viewpoint_remove()
    local vp = bridge.vp
    bridge.vp = nil
    if not is_valid(vp) then return end
    pcall(function() vp:SetStreamingEnable(false) end)
    local ok, err = pcall(function() vp:K2_DestroyComponent(vp) end)
    log("  T5: streaming viewpoint removed: " .. (ok and "OK" or ("failed " .. tostring(err))))
end

local function puppet_take(me)
    local actor, d, kind = find_candidate(me)
    if not actor then
        if not bridge.waiting_logged then
            log("F11: no animatronic or staff bot loaded for now. " ..
                "Searching every " .. BRIDGE_SEARCH_EVERY_S .. " s.")
            bridge.waiting_logged = true
        end
        return false
    end
    local ctrl = nil
    pcall(function() ctrl = actor:GetController() end)
    if not is_valid(ctrl) then pcall(function() ctrl = actor.AIController end) end
    if not is_valid(ctrl) then
        if not bridge.waiting_logged then
            log("F11: AI controller not found for " .. full_name(actor) .. ", new search later")
            bridge.waiting_logged = true
        end
        return false
    end
    bridge.waiting_logged = false
    local brain = nil
    pcall(function() brain = ctrl.BrainComponent end)
    log(string.format("PUPPET OF PLAYER %s: %s %s at %.0f units", OTHER, kind, full_name(actor), d))
    local ok, err = pcall(function() brain:StopLogic("SBCoop T2") end)
    log("  StopLogic: " .. (ok and "OK" or ("failed " .. tostring(err))))
    local ok2, err2 = pcall(function() ctrl:StopMovement() end)
    log("  StopMovement: " .. (ok2 and "OK" or ("failed " .. tostring(err2))))

    local trig, prev = nil, nil
    pcall(function() trig = actor.PlayerCaptureTrigger end)
    if is_valid(trig) then
        pcall(function() prev = trig:GetCollisionEnabled() end)
        local ok3, err3 = pcall(function()
            trig:SetCollisionEnabled(0)          -- NoCollision
            trig:SetGenerateOverlapEvents(false)
        end)
        log("  Capture zone turned off: " .. (ok3 and "OK" or ("failed " .. tostring(err3))) ..
            "  (state before=" .. to_text(prev) .. ")")
    else
        log("  No capture zone on this character")
    end

    bridge.seeker, bridge.ctrl, bridge.brain = actor, ctrl, brain
    bridge.trigger, bridge.trigger_prev = trig, prev
    bridge.vp = nil
    if bridge.viewpoint_on then bridge.vp = viewpoint_add(actor) end
    bridge.vp_names_key, bridge.stuck_ref_d = nil, nil
    viewpoint_report("Viewpoint of the puppet", bridge.vp)
    bridge.active = true
    if bridge.receiving then
        log("  Positions from " .. OTHER .. ": OK. The puppet follows player " .. OTHER .. ".")
    else
        log("  No position from copy " .. OTHER .. " yet: the puppet waits.")
    end
    return true
end

-- restore=false when the puppet no longer exists (gone or level reloaded)
local function puppet_release(restore)
    viewpoint_remove()
    if restore then
        if is_valid(bridge.ctrl) then pcall(function() bridge.ctrl:StopMovement() end) end
        if is_valid(bridge.brain) then
            local ok, err = pcall(function() bridge.brain:RestartLogic() end)
            log("  RestartLogic: " .. (ok and "OK" or ("failed " .. tostring(err))))
        end
        if is_valid(bridge.trigger) then
            local prev = tonumber(bridge.trigger_prev) or 1   -- QueryOnly by default
            local ok4, err4 = pcall(function()
                bridge.trigger:SetCollisionEnabled(prev)
                bridge.trigger:SetGenerateOverlapEvents(true)
            end)
            log("  Capture zone restored (" .. tostring(prev) .. "): " .. (ok4 and "OK" or ("failed " .. tostring(err4))))
        end
    end
    bridge.active = false
    bridge.seeker, bridge.ctrl, bridge.brain, bridge.trigger = nil, nil, nil, nil
end

-- True when the distance has not gone down for BRIDGE_STUCK_S seconds
local function stuck_check(d)
    local now = os.time()
    if d <= BRIDGE_STUCK_MIN_DIST then
        bridge.stuck_ref_d = nil
        return false
    end
    if bridge.stuck_ref_d == nil or d < bridge.stuck_ref_d - BRIDGE_STUCK_PROGRESS then
        bridge.stuck_ref_d, bridge.stuck_since = d, now
        return false
    end
    if now - bridge.stuck_since >= BRIDGE_STUCK_S then
        bridge.stuck_ref_d = nil
        return true
    end
    return false
end

local function bridge_drive()
    if not bridge.active then return end
    local s, ctrl = bridge.seeker, bridge.ctrl
    if not is_valid(s) or not is_valid(ctrl) then
        log("BRIDGE: the puppet is gone (removed by the game or level reloaded). " ..
            "Searching for another puppet.")
        puppet_release(false)
        return
    end
    if not bridge.receiving or not bridge.remote then return end
    local r = bridge.remote
    local ok, here = pcall(function() return s:K2_GetActorLocation() end)
    if not ok or not here then return end
    local dx, dy = r.X - (here.X or 0), r.Y - (here.Y or 0)
    local d = math.sqrt(dx * dx + dy * dy)   -- distance on the ground, without height
    local dz = (here.Z or 0) - r.Z
    bridge.last_dist, bridge.last_dz = d, dz
    local target = { X = r.X, Y = r.Y, Z = r.Z }
    if dz < -BRIDGE_FALL_DIST then
        bridge.falls = bridge.falls + 1
        if bridge.falls <= 5 then
            log(string.format("BRIDGE: the puppet is %.0f units below its target (area not loaded?), teleport", -dz))
        end
        pcall(function() s:K2_TeleportTo(target, { Pitch = 0, Yaw = r.Yaw, Roll = 0 }) end)
        bridge.teleports = bridge.teleports + 1
    elseif d > BRIDGE_TELEPORT_DIST then
        local ok2, res2 = pcall(function()
            return s:K2_TeleportTo(target, { Pitch = 0, Yaw = r.Yaw, Roll = 0 })
        end)
        bridge.teleports = bridge.teleports + 1
        bridge.stuck_ref_d = nil
        log(string.format("BRIDGE: puppet teleported (distance %.0f): %s", d,
            ok2 and ("result=" .. to_text(res2)) or ("failed " .. tostring(res2))))
    elseif stuck_check(d) then
        bridge.stucks = bridge.stucks + 1
        bridge.teleports = bridge.teleports + 1
        if bridge.stucks <= 5 then
            log(string.format("BRIDGE: puppet stuck at %.0f units for %d s (closed door or no path?), teleport",
                d, BRIDGE_STUCK_S))
        end
        pcall(function() s:K2_TeleportTo(target, { Pitch = 0, Yaw = r.Yaw, Roll = 0 }) end)
    elseif d > BRIDGE_ARRIVED_DIST then
        -- MoveToLocation(Dest, AcceptanceRadius, bStopOnOverlap, bUsePathfinding,
        --   bProjectDestinationToNavigation, bCanStrafe, FilterClass, bAllowPartialPath)
        -- Order of the parameters checked in the dump of 29/11 (offsets 0 to 0x20).
        local ok3, res3 = pcall(function()
            return ctrl:MoveToLocation(target, 40.0, false, true, true, false, nil, true)
        end)
        if not ok3 then
            ok3, res3 = pcall(function()
                return ctrl:MoveToLocation(target, 40.0, false, true, true, false, null_class(), true)
            end)
        end
        bridge.moves = bridge.moves + 1
        if bridge.moves <= 3 or not ok3 then
            log(string.format("  MoveToLocation #%d: %s", bridge.moves,
                ok3 and ("result=" .. to_text(res3)) or ("failed " .. tostring(res3))))
        end
    end
end

local function sample_fps(pawn)
    if not pawn then return end
    local gs = StaticFindObject("/Script/Engine.Default__GameplayStatics")
    if not gs then return end
    local ok, dt = pcall(function() return gs:GetWorldDeltaSeconds(pawn) end)
    if ok and type(dt) == "number" and dt > 0 then
        bridge.fps_sum = bridge.fps_sum + 1 / dt
        bridge.fps_n = bridge.fps_n + 1
    end
end

-- Short name of a streaming level: /Game/Maps/Utility/MAP_X -> MAP_X
local function short_level_name(ls)
    local name = nil
    pcall(function() name = ls:GetWorldAssetPackageFName():ToString() end)
    if not name or name == "" or name == "None" then
        pcall(function() name = ls.PackageNameToLoad:ToString() end)
    end
    if not name or name == "" or name == "None" then name = full_name(ls) end
    return name:match("([^/%.]+)$") or name
end

local function get_world(pawn)
    local w = nil
    if pawn then pcall(function() w = pawn:GetWorld() end) end
    if not is_valid(w) and UEHelpers and UEHelpers.GetWorld then
        pcall(function() w = UEHelpers.GetWorld() end)
    end
    if is_valid(w) then return w end
    return nil
end

-- State of the streaming levels of the world (UWorld.StreamingLevels)
local function level_snapshot(pawn)
    local w = get_world(pawn)
    if not w then return nil end
    local list = nil
    pcall(function() list = w.StreamingLevels end)
    if list == nil then return nil end
    local snap = { total = 0, loaded = 0, visible = 0, names = {} }
    for _, ls in ipairs(array_items(list)) do
        if is_valid(ls) then
            snap.total = snap.total + 1
            local loaded, visible = false, false
            pcall(function() loaded = (ls:IsLevelLoaded() == true) end)
            pcall(function() visible = (ls:IsLevelVisible() == true) end)
            if loaded then
                snap.loaded = snap.loaded + 1
                snap.names[short_level_name(ls)] = true
            end
            if visible then snap.visible = snap.visible + 1 end
        end
    end
    if snap.total == 0 then return nil end
    return snap
end

local function sorted_keys_diff(a, b)
    local out = {}
    for k in pairs(a) do if not b[k] then table.insert(out, k) end end
    table.sort(out)
    return out
end

local function vp_names(vp)
    if not is_valid(vp) then return nil end
    local list = {}
    for _, n in ipairs(array_items(call(vp, "GetStreamingLevelNames"))) do table.insert(list, to_text(n)) end
    table.sort(list)
    return list
end

local function puppet_where(pawn)
    if not is_valid(bridge.seeker) then return "" end
    local ok, here = pcall(function() return bridge.seeker:K2_GetActorLocation() end)
    if not ok or not here then return "" end
    local txt = string.format(" (puppet at X=%.0f Y=%.0f", here.X or 0, here.Y or 0)
    if pawn then
        local ok2, d = pcall(distance, pawn, bridge.seeker)
        if ok2 then txt = txt .. string.format(", %.0f m from your Gregory", d / 100) end
    end
    return txt .. ")"
end

local function stats_line(pawn)
    local fps = bridge.fps_n > 0 and string.format("%.0f", bridge.fps_sum / bridge.fps_n) or "?"

    local lv = "?"
    local snap = level_snapshot(pawn)
    if snap then
        lv = string.format("%d of %d (visible %d)", snap.loaded, snap.total, snap.visible)
        if bridge.levels then
            local added = sorted_keys_diff(snap.names, bridge.levels.names)
            local removed = sorted_keys_diff(bridge.levels.names, snap.names)
            if #added > 0 then
                log("T5: areas loaded in the last 5 s: " .. table.concat(added, ", ") .. puppet_where(pawn))
            end
            if #removed > 0 then
                log("T5: areas unloaded in the last 5 s: " .. table.concat(removed, ", ") .. puppet_where(pawn))
            end
        end
        bridge.levels = snap
    end

    local vpinfo = "none"
    local names = vp_names(bridge.vp)
    if names then
        vpinfo = string.format("%d areas asked, all loaded=%s", #names, to_text(call(bridge.vp, "AllLevelsLoaded")))
        local key = table.concat(names, ",")
        if key ~= bridge.vp_names_key then
            bridge.vp_names_key = key
            log(string.format("T5: the viewpoint of the puppet asks for %d areas: %s", #names,
                #names > 0 and table.concat(names, ", ", 1, math.min(#names, 12)) or "none"))
        end
    end

    log(string.format("BRIDGE: %d positions received in 5 s, %d unreadable, distance = %s, height = %s | " ..
        "T5: FPS ~%s, loaded areas = %s, viewpoint of the puppet = %s",
        bridge.stats_got, bridge.stats_bad,
        bridge.last_dist and string.format("%.0f", bridge.last_dist) or "?",
        bridge.last_dz and string.format("%+.0f", bridge.last_dz) or "?",
        fps, lv, vpinfo))
    bridge.stats_got, bridge.stats_bad, bridge.fps_sum, bridge.fps_n = 0, 0, 0, 0
end

local anims_tick   -- step 3, defined with the visual puppets

local function bridge_tick()
    local now = os.time()
    if now ~= bridge.last_beat then
        bridge.last_beat = now
        write_text(HEARTBEAT_PATH, tostring(now))
    end

    local pawn = bridge_pawn()
    if pawn then bridge_send(pawn) end
    bridge_receive(now)
    anims_tick(now)

    if bridge.mode then
        sample_fps(pawn)
        if not bridge.active and pawn and now - bridge.last_search >= BRIDGE_SEARCH_EVERY_S then
            bridge.last_search = now
            puppet_take(pawn)
        end
    end

    bridge.ticks = bridge.ticks + 1
    if bridge.ticks % BRIDGE_DRIVE_EVERY == 0 then bridge_drive() end

    if bridge.mode and now - bridge.last_stats >= 5 then
        bridge.last_stats = now
        stats_line(pawn)
    end
end

-- F11 turns puppet mode on or off. When on, it takes the nearest
-- animatronic (or bot) at once, or waits until one appears, and takes
-- another one if its puppet disappears.
local function bridge_toggle()
    if not bridge.mode then
        log("===== F11 (1/2): PUPPET MODE FOR PLAYER " .. OTHER .. " ON =====")
        bridge.mode, bridge.waiting_logged = true, false
        bridge.moves, bridge.teleports, bridge.falls, bridge.stucks = 0, 0, 0, 0
        bridge.levels, bridge.vp_names_key = nil, nil
        bridge.last_dist, bridge.last_dz = nil, nil
        bridge.last_stats, bridge.stats_got, bridge.stats_bad = os.time(), 0, 0
        bridge.fps_sum, bridge.fps_n = 0, 0
        local me = bridge_pawn()
        if not me then me = FindFirstOf("Gregory_C") end
        if not is_valid(me) then
            log("F11: no local player yet, the puppet will be taken once in the game")
            return
        end
        local greg = FindFirstOf("Gregory_C")
        local gvp = nil
        if is_valid(greg) then pcall(function() gvp = greg.LevelStreamViewpoint end) end
        viewpoint_report("Viewpoint of Gregory (reference)", gvp)
        local names = vp_names(gvp)
        if names then
            log("  Areas asked by Gregory: " .. table.concat(names, ", ", 1, math.min(#names, 12)))
        end
        bridge.levels = level_snapshot(me)
        if bridge.levels then
            log(string.format("  T5: areas loaded at start: %d of %d (visible %d)",
                bridge.levels.loaded, bridge.levels.total, bridge.levels.visible))
        else
            log("  T5: list of the levels of the world unreadable")
        end
        log("  Streaming viewpoint for the puppet: " .. (bridge.viewpoint_on and "OUI" or "NON") ..
            " (F12 to change)")
        bridge.last_search = os.time()
        puppet_take(me)
    else
        log("===== F11 (2/2): PUPPET MODE OFF =====")
        bridge.mode = false
        log(string.format("  move orders: %d, teleports: %d (stuck %d, falls %d), " ..
            "positions received in total: %d, unreadable: %d",
            bridge.moves, bridge.teleports, bridge.stucks, bridge.falls, bridge.got, bridge.unreadable))
        if bridge.active then puppet_release(true) end
    end
end

-- F12: adds or removes the streaming viewpoint of the puppet (T5 comparison)
local function viewpoint_toggle()
    bridge.viewpoint_on = not bridge.viewpoint_on
    log("===== F12: streaming viewpoint of the puppet " ..
        (bridge.viewpoint_on and "ON" or "OFF") .. " =====")
    if bridge.active then
        if bridge.viewpoint_on then
            if not is_valid(bridge.vp) then bridge.vp = viewpoint_add(bridge.seeker) end
        else
            viewpoint_remove()
        end
    end
    bridge.vp_names_key = nil
end

---------------------------------------------------------------------------
-- F2: visual puppets (test T1, plan B)
--   A second Freddy_C of the real class removed the original one (test of
--   29/11). Here the puppets of the other players are plain
--   SkeletalMeshActors with the 3D model and animations of the game, without
--   any logic of Gregory_C or Freddy_C. They are placed by interpolating the
--   received positions (no path finding) and carry a streaming viewpoint
--   (result of test T5).
---------------------------------------------------------------------------

local VIS_SMOOTH_RATE = 12         -- exponential catch-up (per second)
local VIS_PREDICT_MAX = 0.25      -- path prediction: 0.25 s at most
local VIS_SNAP_DIST = 1500        -- beyond this, the puppet is moved at once
local VIS_IDLE_SPEED = 30         -- received speed (units/s) under which we stand still
local VIS_STATE_HOLD = 0.15       -- an animation change must last 0.15 s
-- Unreal character models usually face +Y: turn by -90.
-- Change this if the puppet walks sideways.
local VIS_MESH_YAW_OFFSET = -90
local VIS_CFG = {
    G = { label = "Gregory", run_fallback = nil,
          mesh = "/Game/Model_Assets/Chars/Gregory/RIG_Gregory_.RIG_Gregory_",
          idle = "/Game/Animations/Gregory/Gregory_Idle_Standard.Gregory_Idle_Standard",
          walk = "/Game/Animations/Gregory/Gregory_Walk_Forward.Gregory_Walk_Forward",
          run  = "/Game/Animations/Gregory/Gregory_Run_Forward.Gregory_Run_Forward",
          cidle = "/Game/Animations/Gregory/Gregory_Idle_Standard_Crouched.Gregory_Idle_Standard_Crouched",
          cwalk = "/Game/Animations/Gregory/Gregory_Walk_Forward_Crouched.Gregory_Walk_Forward_Crouched" },
    -- Freddy driven by the AI has no IsSprinting: running above 600 units/s
    F = { label = "Freddy", run_fallback = 600,
          mesh = "/Game/Model_Assets/Chars/Freddy/RIG_Glamrock_Freddy.RIG_Glamrock_Freddy",
          idle = "/Game/Animations/Freddy/Freddy_Idle_Standard_Loop.Freddy_Idle_Standard_Loop",
          walk = "/Game/Animations/Freddy/Freddy_Walk.Freddy_Walk",
          run  = "/Game/Animations/Freddy/Freddy_Run.Freddy_Run" },
    -- Animatronics of the host (step 3). Assets checked in the object dump of
    -- 03/12 (Steam). Roxy and Monty come later: their models were not loaded
    -- in that dump.
    CHICA = { label = "Chica", run_fallback = nil, no_viewpoint = true,
          mesh = "/Game/Model_Assets/Chars/Chica/RIG_Glamrock_Chica.RIG_Glamrock_Chica",
          idle = "/Game/Animations/Chica/Chica_Idle_LOOP.Chica_Idle_LOOP",
          walk = "/Game/Animations/Chica/Chica_Walk_LOOP.Chica_Walk_LOOP",
          run  = "/Game/Animations/Chica/Chica_Run.Chica_Run",
          stun = "/Game/Animations/Chica/Chica_Stun_Loop.Chica_Stun_Loop",
          scan = "/Game/Animations/Chica/Chica_Idle_ScanBoth.Chica_Idle_ScanBoth",
          -- Loaded only when needed (see vis_play). Garbage rummaging, and the
          -- search of a hiding place by its type (EHideObjectType: 2 Locker,
          -- 3 PhotoBooth, 4 FirstAidBooth, 5 Stroller, 6 ServiceCart, 7 Kiosk,
          -- 8 BeverageCart). Enum and animation names come from the dump of
          -- 03/12; the pairs are matched by name (BeverageCart -> Chica_Search_Cart).
          -- 1 Table has no Chica animation: she scans instead.
          lazy = {
              rummage = "/Game/Animations/Chica/Chica_Rummage_LOOP.Chica_Rummage_LOOP",
              search2 = "/Game/Animations/Chica/Chica_Search_Locker.Chica_Search_Locker",
              search3 = "/Game/Animations/Chica/Chica_Search_Photobooth.Chica_Search_Photobooth",
              search4 = "/Game/Animations/Chica/Chica_Search_FirstAid.Chica_Search_FirstAid",
              search5 = "/Game/Animations/Chica/Chica_Search_Stroller.Chica_Search_Stroller",
              search6 = "/Game/Animations/Chica/Chica_Search_ServiceCart.Chica_Search_ServiceCart",
              search7 = "/Game/Animations/Chica/Chica_Search_Kiosk.Chica_Search_Kiosk",
              search8 = "/Game/Animations/Chica/Chica_Search_Cart.Chica_Search_Cart",
          },
          -- played once (they stop on their last frame), not in a loop
          once = { search2 = true, search3 = true, search4 = true, search5 = true,
                   search6 = true, search7 = true, search8 = true } },
}

-- Automatic puppets, one pair (Gregory + Freddy) per remote player.
-- players[key] = { name, G, F }; cooldown[key] = (real) time before which its
-- puppets are not made again after a failure or a disappearance.
local VIS_RETRY_S = 5
local vis = { on = true, players = {}, cooldown = {}, last_stats = -1, last_t = nil }

local function load_asset(path)
    local obj = StaticFindObject(path)
    if is_valid(obj) then return obj, "already in memory" end
    local ok, res = pcall(function() return LoadAsset(path) end)
    if ok and is_valid(res) then return res, "loaded by LoadAsset" end
    obj = StaticFindObject(path)
    if is_valid(obj) then return obj, "loaded by LoadAsset" end
    return nil, "NOT FOUND" .. (ok and "" or (" (" .. tostring(res) .. ")"))
end

local function vis_spawn(kind, pos)
    local cfg = VIS_CFG[kind]
    log("VISUAL: making the puppet " .. cfg.label)
    local cls = StaticFindObject("/Script/Engine.SkeletalMeshActor")
    local gs = StaticFindObject("/Script/Engine.Default__GameplayStatics")
    local ctx = bridge_pawn() or FindFirstOf("Gregory_C")
    if not is_valid(cls) or not gs or not is_valid(ctx) then
        log("  class SkeletalMeshActor, GameplayStatics or local player not found")
        return nil
    end
    local mesh, how = load_asset(cfg.mesh)
    log("  model " .. cfg.mesh:match("([^%.]+)$") .. ": " .. how)
    if not mesh then return nil end
    -- Animations are kept by path, not as objects: one loaded by LoadAsset is
    -- used by nothing in the game until it plays, so the game's garbage
    -- collector can free it, and playing a freed animation crashes the game
    -- (crash of 03/12, 19:55: Chica puppet, about 35 s after LoadAsset).
    -- vis_play finds it again (or loads it again) right before playing it.
    local anims = {}
    for _, st in ipairs({ "idle", "walk", "run", "cidle", "cwalk", "stun", "scan" }) do
        if cfg[st] then
            local a, h2 = load_asset(cfg[st])
            if a then anims[st] = cfg[st] end
            log("  animation " .. st .. " (" .. cfg[st]:match("([^%.]+)$") .. "): " .. h2)
        end
    end
    for st, path in pairs(cfg.lazy or {}) do anims[st] = path end
    local t = { Rotation = { X = 0, Y = 0, Z = 0, W = 1 }, Translation = { X = pos.X, Y = pos.Y, Z = pos.Z },
                Scale3D = { X = 1, Y = 1, Z = 1 } }
    local actor, err = nil, nil
    -- 1 = AlwaysSpawn (no collision, the puppet does not need free space)
    pcall(function() actor = gs:BeginDeferredActorSpawnFromClass(ctx, cls, t, 1, nil) end)
    if not is_valid(actor) then
        local _
        _, err = pcall(function() actor = gs:BeginDeferredActorSpawnFromClass(ctx, cls, t, 1, null_class()) end)
    end
    if not is_valid(actor) then
        log("  spawn failed: " .. tostring(err))
        return nil
    end
    local ok2, err2 = pcall(function() gs:FinishSpawningActor(actor, t) end)
    log("  spawn: " .. full_name(actor) .. "; FinishSpawningActor: " ..
        (ok2 and "OK" or ("failed " .. tostring(err2))))
    local comp = nil
    pcall(function() comp = actor.SkeletalMeshComponent end)
    if not is_valid(comp) then
        log("  SkeletalMeshComponent not found: puppet removed")
        pcall(function() actor:K2_DestroyActor() end)
        return nil
    end
    local steps = {
        { "SetMobility(Movable)", function() comp:SetMobility(2) end },
        { "SetSkeletalMesh", function() comp:SetSkeletalMesh(mesh, true) end },
        { "SetCollisionEnabled(none)", function() comp:SetCollisionEnabled(0) end },
        { "SetAnimationMode(single animation)", function() comp:SetAnimationMode(1) end },
    }
    for _, s in ipairs(steps) do
        local ok3, e3 = pcall(s[2])
        log("  " .. s[1] .. ": " .. (ok3 and "OK" or ("failed " .. tostring(e3))))
    end
    local p = { kind = kind, cfg = cfg, actor = actor, comp = comp, anims = anims, state = nil,
                x = pos.X, y = pos.Y, z = pos.Z, speed = 0, gap = 0, hidden = false,
                want = nil, want_since = 0, run = false,
                switches = 0, snaps = 0, vp = nil }
    if not cfg.no_viewpoint then p.vp = viewpoint_add(actor) end
    return p
end

-- The animation object is looked up by its path each time (see vis_spawn) and
-- played in the same frame: the garbage collector cannot free it in between.
-- Once playing, the puppet's component keeps it.
local function vis_play(p, st)
    if p.state == st then return end
    local path = p.anims[st] or p.anims.idle
    if not path then return end
    local a, how = load_asset(path)
    local ok, err = false, "animation " .. how
    local loop = not (p.cfg.once and p.cfg.once[st])
    if a then ok, err = pcall(function() p.comp:PlayAnimation(a, loop) end) end
    if p.state == nil or not ok or how ~= "already in memory" or (p.cfg.lazy and p.cfg.lazy[st]) then
        log(string.format("  VISUAL %s: animation %s: %s%s", p.cfg.label, st,
            ok and "OK" or ("failed " .. tostring(err)),
            (a and how ~= "already in memory") and
                ((p.cfg.lazy and p.cfg.lazy[st]) and " (loaded)" or " (freed by the game, loaded again)") or ""))
    end
    -- also on failure: no new load attempt every frame, only on the next change
    p.state = st
    p.switches = p.switches + 1
end

local function vis_set_hidden(p, hidden)
    if p.hidden == hidden then return end
    pcall(function() p.actor:SetActorHiddenInGame(hidden) end)
    p.hidden = hidden
end

-- tgt: received pose (centre of the capsule, yaw, half-height, speed, sprint,
-- reception time T), or nil to hide. Called every frame.
local function vis_update(p, tgt, dt, now)
    if not is_valid(p.actor) then return false end
    if not tgt then
        vis_set_hidden(p, true)
        return true
    end
    vis_set_hidden(p, false)
    local h = (tgt.H and tgt.H > 0) and tgt.H or 90
    -- Prediction: the received position moves on with the received speed
    local age = math.min(math.max(now - (tgt.T or now), 0), VIS_PREDICT_MAX)
    local vx, vy = tgt.VX or 0, tgt.VY or 0
    -- feet: centre of the capsule minus its half height, or the model's own
    -- position when it is sent (animatronics: MZ, with its yaw in MYaw)
    local fx, fy, fz = tgt.X + vx * age, tgt.Y + vy * age, tgt.MZ or (tgt.Z - h)
    local dx, dy, dz = fx - p.x, fy - p.y, fz - p.z
    local dist = math.sqrt(dx * dx + dy * dy)
    if dist > VIS_SNAP_DIST or math.abs(dz) > 500 then
        p.x, p.y, p.z = fx, fy, fz
        p.snaps = p.snaps + 1
    else
        local a = 1 - math.exp(-dt * VIS_SMOOTH_RATE)
        p.x, p.y, p.z = p.x + dx * a, p.y + dy * a, p.z + dz * a
    end
    p.gap = dist
    pcall(function()
        p.actor:K2_TeleportTo({ X = p.x, Y = p.y, Z = p.z },
            { Pitch = 0, Yaw = tgt.MYaw or ((tgt.Yaw or 0) + VIS_MESH_YAW_OFFSET), Roll = 0 })
    end)
    -- Animation from the data of the other player, not from our own moves
    p.speed = math.sqrt(vx * vx + vy * vy)
    p.run = tgt.Run or (p.cfg.run_fallback ~= nil and p.speed >= p.cfg.run_fallback)
    local st
    local search_st = tgt.Search and ("search" .. tgt.Search)
    if tgt.Stun and p.anims.stun then
        st = "stun"
    elseif search_st and p.anims[search_st] then
        st = search_st
    elseif tgt.Rummage and p.anims.rummage then
        st = "rummage"
    elseif (tgt.Scan or tgt.Search) and p.anims.scan and p.speed < VIS_IDLE_SPEED then
        st = "scan"
    elseif tgt.Kind == "C" and p.anims.cidle then
        st = (p.speed >= VIS_IDLE_SPEED) and "cwalk" or "cidle"
    elseif p.speed < VIS_IDLE_SPEED then st = "idle"
    elseif p.run then st = "run"
    else st = "walk" end
    if p.state == nil then
        vis_play(p, st)
    elseif st ~= p.state then
        if p.want ~= st then p.want, p.want_since = st, now end
        if now - p.want_since >= VIS_STATE_HOLD then vis_play(p, st) end
    else
        p.want = nil
    end
    return true
end

local function vis_desc(p)
    if not p then return "missing" end
    if p.hidden then return "hidden" end
    return string.format("anim %s, received speed %.0f, sprint %s, distance %.0f",
        tostring(p.state), p.speed, p.run and "yes" or "no", p.gap)
end

-- Removes the pair of puppets of a remote player
local function vis_remove(key, why)
    local pl = vis.players[key]
    if not pl then return end
    vis.players[key] = nil
    log("VISUAL: puppets " .. pl.de .. " removed (" .. why .. ")")
    for _, k in ipairs({ "G", "F" }) do
        local p = pl[k]
        if p and is_valid(p.actor) then
            local ok, err = pcall(function() p.actor:K2_DestroyActor() end)
            log(string.format("  %s: %d animation changes, %d snaps; removal: %s",
                p.cfg.label, p.switches, p.snaps, ok and "OK" or ("failed " .. tostring(err))))
        end
    end
end

-- Makes the pair of puppets of a remote player, where the player is
local function vis_add(key, rm, now)
    local r = rm.r
    log("VISUAL: " .. rm.name .. ": making its puppets")
    local h = (r.H and r.H > 0) and r.H or 90
    local pl = { name = rm.name, de = rm.de }
    pl.G = vis_spawn("G", { X = r.X, Y = r.Y, Z = r.Z - h })
    local fsrc = r.F or r
    local fh = (fsrc.H and fsrc.H > 0) and fsrc.H or 90
    pl.F = vis_spawn("F", { X = fsrc.X + (r.F and 0 or 200), Y = fsrc.Y, Z = fsrc.Z - fh })
    log(string.format("VISUAL: puppets %s ready (Gregory %s, Freddy %s)",
        rm.de, pl.G and "OK" or "FAILED", pl.F and "OK" or "FAILED"))
    vis.players[key] = pl
    if not (pl.G and pl.F) then
        -- failure: remove what exists and try again later
        vis_remove(key, "incomplete spawn, new try in " .. VIS_RETRY_S .. " s")
        vis.cooldown[key] = now + VIS_RETRY_S
    end
end

---------------------------------------------------------------------------
-- Step 3: shared animatronics
--   The host's game keeps its AI. Its mod writes the animatronics it sees in
--   anims_<X>.txt; the relay sends them to the clients (message type 11) and
--   writes anims_in_<X>.txt there. Each client hides and pauses its own
--   animatronics (brain stopped, no capture, no collision) and shows the
--   host's ones as visual puppets instead. Leaving the session gives the local
--   animatronics back. Names checked in the object dump of 03/12:
--   AISeeker_C variables ManagedAIType (EFNAFAISpawnType: 0 Chica, 1 Roxy,
--   2 Monty), IsShatteredType, InChaseMode, Stunned, RunningSearchAnim;
--   Character.Mesh, SceneComponent K2_GetComponentLocation/Rotation,
--   Actor SetActorEnableCollision.
---------------------------------------------------------------------------

local ANIM_OUT = MOD_DIR .. "/anims_" .. INSTANCE .. ".txt"
local ANIM_IN = MOD_DIR .. "/anims_in_" .. INSTANCE .. ".txt"
local ANIM_STALE_S = 3       -- no new list from the host for 3 s: puppets removed
local ANIM_SCAN_EVERY_S = 1  -- client: looks for new local animatronics every second
local ANIM_MAX = 12          -- animatronics sent at most
local ANIM_CFG = { [0] = "CHICA" }   -- shown types (normal versions only, for now)
local ANIM_NAMES = { [0] = "Chica", [1] = "Roxy", [2] = "Monty" }

local anims = {
    -- host
    ids = {}, next_id = 0, seq = 0, sent_logged = false, list = {}, list_time = -1, doing = {},
    -- client
    remote = {}, in_seq = nil, in_seq_time = -1, ever = false, puppets = {},
    unshown_logged = {}, neutral = {}, last_scan = -1,
}

local function anim_flags(a)
    local f = ""
    local function flag(prop, letter)
        local ok, v = pcall(function() return a[prop] end)
        if ok and v == true then f = f .. letter end
    end
    local okh, hidden = pcall(function() return a.bHidden end)
    if not (okh and hidden == true) then f = f .. "V" end
    flag("IsShatteredType", "S")
    flag("InChaseMode", "C")
    flag("Stunned", "T")
    flag("RunningSearchAnim", "R")
    -- What her animation blueprint plays (Animatronic_ABP_MASTER_C variables,
    -- dump of 03/12): searching a hiding place ("H" + EHideObjectType number)
    -- or rummaging in garbage ("U").
    pcall(function()
        local ai = a.Mesh:GetAnimInstance()
        if not is_valid(ai) then return end
        if ai.isSearching == true then
            local ht = tonumber(ai.HideType)
            if ht and ht >= 0 and ht <= 9 then f = f .. "H" .. math.floor(ht) end
        end
        if ai.isRummaging == true then f = f .. "U" end
    end)
    return f == "" and "-" or f
end

-- Host: one line per animatronic, model position and yaw (no offset to guess).
-- FindAllOf goes through every object of the game: the list of animatronics
-- is searched again once per second only, their positions 20 times per second.
local function anims_host(now)
    if now ~= anims.list_time then
        anims.list_time = now
        anims.list = FindAllOf("AISeeker_C") or {}
    end
    local lines = {}
    for _, a in ipairs(anims.list) do
        if #lines >= ANIM_MAX then break end
        if is_valid(a) then
            local key = full_name(a)
            local id = anims.ids[key]
            if not id then
                anims.next_id = anims.next_id + 1
                id = anims.next_id
                anims.ids[key] = id
            end
            local fl = anim_flags(a)
            local ok, line = pcall(function()
                local t = tonumber(a.ManagedAIType) or -1
                local mesh = a.Mesh
                local l = mesh:K2_GetComponentLocation()
                local r = mesh:K2_GetComponentRotation()
                local v = a:GetVelocity()
                return string.format("%d %d %s %.1f %.1f %.1f %.1f %.1f %.1f",
                    id, t, fl, l.X, l.Y, l.Z, r.Yaw, v.X or 0, v.Y or 0)
            end)
            if ok and line then lines[#lines + 1] = line end
            -- log what she does (search of a hiding place, rummaging), on change
            local doing = (fl:match("H%d") or "") .. (fl:find("U") and "U" or "")
            if anims.doing[id] ~= doing then
                if anims.doing[id] ~= nil or doing ~= "" then
                    log("ANIMATRONICS: host's animatronic " .. id .. ": " ..
                        (doing == "" and "back to normal" or
                         ((fl:match("H(%d)") and ("searches a hiding place (type " .. fl:match("H(%d)") .. ")") or "") ..
                          (fl:find("U") and ((fl:match("H%d") and ", " or "") .. "rummages") or ""))))
                end
                anims.doing[id] = doing
            end
        end
    end
    anims.seq = anims.seq + 1
    write_raw(ANIM_OUT, "A " .. anims.seq .. "\n" .. table.concat(lines, "\n") ..
        (#lines > 0 and "\n" or "") .. "E\n")
    if not anims.sent_logged and #lines > 0 then
        anims.sent_logged = true
        log("ANIMATRONICS: host, " .. #lines .. " animatronic(s) sent to the other players")
    end
end

-- Client: reads the host's list. A list is complete when it ends with "E".
local function anims_read(now)
    local txt = read_all(ANIM_IN)
    if not txt then return end
    local seq = txt:match("^A (%d+)\n")
    if not seq or not txt:match("\nE\n$") then return end
    if seq == anims.in_seq then return end
    anims.in_seq, anims.in_seq_time = seq, now
    if not anims.ever then
        anims.ever = true
        log("ANIMATRONICS: the host shares its animatronics; local ones are paused and hidden")
    end
    local seen = {}
    for line in txt:gmatch("([^\n]+)\n") do
        local id, t, fl, x, y, z, yaw, vx, vy =
            line:match("^(%d+) (%-?%d+) (%S+) (%S+) (%S+) (%S+) (%S+) (%S+) (%S+)$")
        if id then
            local r = { X = tonumber(x), Y = tonumber(y), MZ = tonumber(z), MYaw = tonumber(yaw),
                        VX = tonumber(vx), VY = tonumber(vy), T = now_real(), Type = tonumber(t),
                        Visible = fl:find("V") ~= nil, Shattered = fl:find("S") ~= nil,
                        Run = fl:find("C") ~= nil, Stun = fl:find("T") ~= nil, Scan = fl:find("R") ~= nil,
                        Search = tonumber(fl:match("H(%d)")), Rummage = fl:find("U") ~= nil }
            if r.X and r.Y and r.MZ and r.MYaw then
                anims.remote[id] = r
                seen[id] = true
            end
        end
    end
    for id in pairs(anims.remote) do
        if not seen[id] then anims.remote[id] = nil end
    end
end

-- Client: pause and hide the local animatronics (new ones are found every second)
local function anims_neutralize(now)
    if now - anims.last_scan < ANIM_SCAN_EVERY_S then return end
    anims.last_scan = now
    for _, a in ipairs(FindAllOf("AISeeker_C") or {}) do
        local key = is_valid(a) and full_name(a)
        if key and not anims.neutral[key] then
            local n = { actor = a, brain = nil, trigger = nil, trigger_prev = nil }
            pcall(function()
                local c = a:GetController()
                if is_valid(c) and is_valid(c.BrainComponent) then
                    n.brain = c.BrainComponent
                    n.brain:StopLogic("SBCOOP: the host's animatronics are shown")
                end
            end)
            pcall(function()
                local tr = a.PlayerCaptureTrigger
                if is_valid(tr) then
                    n.trigger = tr
                    n.trigger_prev = tr:GetCollisionEnabled()
                    tr:SetCollisionEnabled(0)
                end
            end)
            pcall(function() a:SetActorHiddenInGame(true) end)
            pcall(function() a:SetActorEnableCollision(false) end)
            anims.neutral[key] = n
            log("ANIMATRONICS: local " .. key .. " paused and hidden (brain " ..
                (n.brain and "stopped" or "not found") .. ", capture " .. (n.trigger and "off" or "not found") .. ")")
        end
    end
end

-- Gives the local animatronics back (leaving the session, or not a client any more)
local function anims_restore(why)
    local n_back = 0
    for key, n in pairs(anims.neutral) do
        if is_valid(n.actor) then
            pcall(function() n.actor:SetActorHiddenInGame(false) end)
            pcall(function() n.actor:SetActorEnableCollision(true) end)
            if n.trigger and is_valid(n.trigger) then
                pcall(function() n.trigger:SetCollisionEnabled(n.trigger_prev or 1) end)
            end
            if n.brain and is_valid(n.brain) then pcall(function() n.brain:RestartLogic() end) end
            n_back = n_back + 1
        end
        anims.neutral[key] = nil
    end
    for id, p in pairs(anims.puppets) do
        if is_valid(p.actor) then pcall(function() p.actor:K2_DestroyActor() end) end
        anims.puppets[id] = nil
    end
    anims.remote, anims.in_seq, anims.ever = {}, nil, false
    if n_back > 0 then log("ANIMATRONICS: " .. n_back .. " local animatronic(s) given back (" .. why .. ")") end
end

-- Called by the bridge loop (20 times per second)
anims_tick = function(now)
    if bridge.role == "hote" then
        anims_host(now)
    elseif bridge.role == "client" then
        anims_read(now)
        if anims.ever then
            anims_neutralize(now)
            if anims.in_seq and now - anims.in_seq_time >= ANIM_STALE_S then
                anims.remote = {}
            end
        end
    end
    if bridge.role ~= "client" and (anims.ever or next(anims.neutral)) then
        anims_restore(bridge.role and "not a client any more" or "left the session")
    end
end

local function anims_clear_puppets(why)
    for id, p in pairs(anims.puppets) do
        if is_valid(p.actor) then pcall(function() p.actor:K2_DestroyActor() end) end
        anims.puppets[id] = nil
        log("ANIMATRONICS: puppet of animatronic " .. id .. " removed (" .. why .. ")")
    end
end

-- Called every frame with the players' puppets
local function anims_vis_tick(dt, now)
    for id, p in pairs(anims.puppets) do
        local r = anims.remote[id]
        if not r or not r.Visible or not is_valid(p.actor) then
            if is_valid(p.actor) then pcall(function() p.actor:K2_DestroyActor() end) end
            anims.puppets[id] = nil
            log("ANIMATRONICS: puppet of animatronic " .. id .. " removed")
        end
    end
    for id, r in pairs(anims.remote) do
        local cfg = ANIM_CFG[r.Type]
        if r.Visible and not anims.puppets[id] and not r.Shattered and cfg then
            local p = vis_spawn(cfg, { X = r.X, Y = r.Y, Z = r.MZ })
            if p then
                anims.puppets[id] = p
                log("ANIMATRONICS: puppet of " .. (ANIM_NAMES[r.Type] or "?") .. " (host number " .. id .. ") made")
            else
                r.Visible = false   -- failed: try again with the next list
            end
        elseif r.Visible and (not cfg or r.Shattered) then
            local k = tostring(r.Type) .. (r.Shattered and "S" or "")
            if not anims.unshown_logged[k] then
                anims.unshown_logged[k] = true
                log("ANIMATRONICS: " .. (ANIM_NAMES[r.Type] or ("type " .. tostring(r.Type))) ..
                    (r.Shattered and " (shattered)" or "") .. " of the host is not shown yet")
            end
        end
    end
    for id, p in pairs(anims.puppets) do
        vis_update(p, anims.remote[id], dt, now)
    end
end

local function vis_tick(dt, now)
    if not vis.on then return end
    dt = dt or 0.016
    now = now or now_real()
    -- players gone, or silent for BRIDGE_STALE_S (game closed, loading, paused):
    -- a frozen puppet is removed and made again when positions come back
    for key, pl in pairs(vis.players) do
        local rm = bridge.remotes[key]
        if not rm then
            vis_remove(key, pl.name .. " left")
        elseif not rm.receiving then
            vis_remove(key, "no new position for " .. BRIDGE_STALE_S .. " s")
        end
    end
    -- new players: our own pawn is needed to spawn
    for key, rm in pairs(bridge.remotes) do
        if not vis.players[key] and rm.receiving and rm.r and now >= (vis.cooldown[key] or -1)
            and bridge_pawn() then
            vis_add(key, rm, now)
        end
    end
    -- update of each pair
    for key, pl in pairs(vis.players) do
        local r = bridge.remotes[key].r
        -- Remote Gregory visible only outside Freddy; remote Freddy = pawn when inside
        local gt = (r.Kind == "G" or r.Kind == "C") and r or nil
        local ft = (r.Kind == "F") and r or r.F
        local lost = nil
        if not vis_update(pl.G, gt, dt, now) then lost = "Gregory" end
        if not vis_update(pl.F, ft, dt, now) then lost = "Freddy" end
        if lost then
            vis_remove(key, "the puppet " .. lost .. " is gone, level reloaded? New try in " ..
                VIS_RETRY_S .. " s")
            vis.cooldown[key] = now + VIS_RETRY_S
        end
    end
    anims_vis_tick(dt, now)
    local sec = os.time()
    if sec - vis.last_stats >= 5 then
        vis.last_stats = sec
        local keys = {}
        for key in pairs(vis.players) do keys[#keys + 1] = key end
        table.sort(keys)
        for _, key in ipairs(keys) do
            local pl, r = vis.players[key], bridge.remotes[key].r
            log(string.format("VISUAL: %s %s | Gregory: %s | Freddy: %s | local Freddy valid = %s",
                pl.name, kind_text(r), vis_desc(pl.G), vis_desc(pl.F), tostring(local_freddy() ~= nil)))
        end
    end
end

-- F2: hides or shows the puppets of the other players (shown by default)
local function vis_toggle()
    if not vis.on then
        log("===== F2: PUPPETS OF THE OTHER PLAYERS SHOWN =====")
        vis.on, vis.cooldown = true, {}
        vis.last_stats = os.time()
        log("  Local Freddy before: " .. full_name(local_freddy()))
        local me = bridge_pawn()
        if me then
            local mws, sp = "?", "?"
            pcall(function() mws = string.format("%.0f", me.CharacterMovement.MaxWalkSpeed) end)
            pcall(function()
                local v = me:GetVelocity()
                sp = string.format("%.0f", math.sqrt((v.X or 0) ^ 2 + (v.Y or 0) ^ 2))
            end)
            log("  My player: current max speed " .. mws .. ", current speed " .. sp ..
                ", sprint " .. (is_sprinting(me) and "yes" or "no"))
        end
        vis.last_t = nil
        vis_tick()
    else
        log("===== F2: PUPPETS OF THE OTHER PLAYERS HIDDEN =====")
        vis.on = false
        local keys = {}
        for key in pairs(vis.players) do keys[#keys + 1] = key end
        for _, key in ipairs(keys) do vis_remove(key, "F2") end
        anims_clear_puppets("F2")
        log("  Local Freddy after: " .. full_name(local_freddy()) .. " (must still be valid)")
    end
end

local function start_bridge()
    os.remove(BRIDGE_OUT)   -- deletes an old position file of this copy
    game_loop(BRIDGE_PERIOD_MS, "bridge", function()
        bridge_tick()
        return false
    end)
    game_loop(16, "visual puppets", function()
        if not vis.on then
            vis.last_t = nil
            return false
        end
        local now = now_real()
        local dt = vis.last_t and (now - vis.last_t) or 0.016
        if dt <= 0 or dt > 0.5 then dt = 0.016 end
        vis.last_t = now
        vis_tick(dt, now)
        return false
    end, true)
end

---------------------------------------------------------------------------
-- Passive watching: creation of cinematic players
---------------------------------------------------------------------------

pcall(function()
    NotifyOnNewObject("/Script/LevelSequence.LevelSequencePlayer", function(obj)
        log("NEW LevelSequencePlayer: " .. full_name(obj))
    end)
end)

---------------------------------------------------------------------------
-- Keys
---------------------------------------------------------------------------

RegisterKeyBind(Key.F1, function()
    ExecuteInGameThread(function() safe("F1", puppet_step) end)
end)

RegisterKeyBind(Key.F2, function()
    ExecuteInGameThread(function() safe("F2", vis_toggle) end)
end)

RegisterKeyBind(Key.F3, function()
    ExecuteInGameThread(function() safe("F3", screamer_test, false) end)
end)

RegisterKeyBind(Key.F4, function()
    ExecuteInGameThread(function() safe("F4", progression_report) end)
end)

RegisterKeyBind(Key.F5, function()
    ExecuteInGameThread(function() safe("F5", snapshot_player) end)
end)

RegisterKeyBind(Key.F6, function()
    ExecuteInGameThread(function() safe("F6", inventory) end)
end)

RegisterKeyBind(Key.F7, function()
    ExecuteInGameThread(function()
        if tracing then safe("F7 stop", stop_tracing) else safe("F7 start", start_tracing) end
    end)
end)

RegisterKeyBind(Key.F8, function()
    safe("F8", drop_marker)
end)

RegisterKeyBind(Key.F9, function()
    ExecuteInGameThread(function()
        log("F9: object dump running (UE4SS_ObjectDump.txt)...")
        safe("F9", DumpAllObjects)
        log("F9: dump done.")
    end)
end)

RegisterKeyBind(Key.F11, function()
    ExecuteInGameThread(function() safe("F11", bridge_toggle) end)
end)

RegisterKeyBind(Key.F12, function()
    ExecuteInGameThread(function() safe("F12", viewpoint_toggle) end)
end)

log("=================================================================")
log("Mod " .. MOD_NAME .. " v" .. MOD_VERSION .. " loaded. Copy " .. INSTANCE ..
    ". Folder: " .. MOD_DIR)
start_bridge()
log("Bridge started: writes " .. BRIDGE_OUT .. ", reads " .. NET_IN .. " when the relay runs" ..
    (DIRECT_MODE and (", otherwise " .. BRIDGE_IN .. " (direct_mode.txt found)") or ""))
log("Puppets of the other players: automatic, " .. MAX_REMOTES .. " remote players at most (F2 to hide them)")
log("Loops: " .. (HAS_GAME_LOOP and "LoopInGameThreadWithDelay (game thread)"
    or "LoopAsync (fallback: this UE4SS version has no LoopInGameThreadWithDelay)") ..
    "; visual puppets: " .. (HAS_FRAME_LOOP and "every frame (LoopInGameThreadAfterFrames)"
    or "every 16 ms"))
