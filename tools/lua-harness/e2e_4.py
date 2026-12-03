"""
End-to-end test with 4 players: four simulated copies of the mod (Lua), each in
its own folder (like 4 PCs), linked by 4 real relays (1 host, 3 clients) over
local UDP. Each mod must show 3 pairs of puppets; when a client stops, the
3 others remove its pair.

Usage: python e2e_4.py <SBCOOP mod folder> <relay binary>
"""
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

from harness_bridge import load_instance, log_of

src_mod = Path(sys.argv[1]).resolve()
relay_bin = sys.argv[2]
failures = []


def check(cond, label):
    print(("OK   " if cond else "FAIL ") + " " + label)
    if not cond:
        failures.append(label)


def tick(instances):
    now = int(time.time())
    for lua in instances:
        lua.globals().CLOCK = now
        lua.eval("run_loops()")
        lua.eval("run_vis()")


root = Path(tempfile.mkdtemp(prefix="sbcoop_e2e4_"))
mods, mods_lua, procs = [], [], []
try:
    for n in range(4):
        d = root / f"pc{n + 1}" / "SBCOOP"
        shutil.copytree(src_mod, d)
        mods.append(d)
        lua = load_instance(d, int(time.time()))
        # each player somewhere else: X = 1000, 2000, 3000, 4000
        lua.eval(f"function() greg.loc = {{ X = {1000 * (n + 1)}, Y = 0, Z = 90 }} end")()
        mods_lua.append(lua)

    def relay(args, d, name):
        return subprocess.Popen([relay_bin, "-dir", str(d), "-port", "17841", "-password", "secret",
                                 "-copy", "A", "-name", name] + args,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)

    procs.append(relay(["-host"], mods[0], "host"))
    time.sleep(0.3)
    for n in range(1, 4):
        procs.append(relay(["-join", "127.0.0.1"], mods[n], f"pc{n + 1}"))

    t_end = time.time() + 5
    while time.time() < t_end:
        tick(mods_lua)
        time.sleep(0.05)

    for n, lua in enumerate(mods_lua):
        nv = lua.eval("#puppets('RIG_Gregory_') + #puppets('RIG_Glamrock_Freddy')")
        gl = lua.eval("gx_list()")
        others = ",".join(str(1000 * (k + 1)) for k in range(4) if k != n)
        check(nv == 6 and gl == others, f"PC {n + 1}: 3 pairs at the positions of the others ({gl})")
    # step 3: each client shows the host's Chica (PC 1 is the host)
    nc = [lua.eval("#puppets('RIG_Glamrock_Chica')") for lua in mods_lua]
    check(nc == [0, 1, 1, 1], f"the 3 clients show the host's Chica, the host none ({nc})")

    # the client of PC 3 stops (Ctrl+C): the others remove its pair
    procs[2].send_signal(2)
    procs[2].communicate(timeout=5)
    t_end = time.time() + 4
    while time.time() < t_end:
        tick(mods_lua)
        time.sleep(0.05)
    for n in (0, 1, 3):
        gl = mods_lua[n].eval("gx_list()")
        others = ",".join(str(1000 * (k + 1)) for k in range(4) if k not in (n, 2))
        check(gl == others, f"PC {n + 1}: pair of PC 3 removed after it left ({gl})")
    check(re.search(r"BRIDGE: player \d left", log_of(mods[0], "A")) is not None, "departure logged by the host")
    check(all("ERROR" not in log_of(d, "A") for d in mods), "no Lua error on the 4 PCs")
finally:
    for p in procs:
        if p.poll() is None:
            p.send_signal(2)
    for p in procs:
        try:
            p.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            p.kill()
    shutil.rmtree(root, ignore_errors=True)

print()
if failures:
    print(f"{len(failures)} failure(s)")
    sys.exit(1)
print("End to end with 4: all checks pass.")
