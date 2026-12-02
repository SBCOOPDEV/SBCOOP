"""
End-to-end test: two simulated copies of the mod (Lua, through lupa) linked
by two real relays (the launcher built for Linux) over local UDP, as on one PC.

Usage: python e2e_relay.py path/SBCOOP path/launcher_linux
"""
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


def tick(instances, clock):
    for lua in instances:
        lua.globals().CLOCK = clock
        lua.eval("run_loops()")


work = Path(tempfile.mkdtemp(prefix="sbcoop_e2e_"))
mod = work / "SBCOOP"
shutil.copytree(src_mod, mod)
procs = []
try:
    now = int(time.time())
    a = load_instance(mod, now)
    for _ in range(3):
        tick([a], int(time.time()))
        time.sleep(0.05)
    b = load_instance(mod, int(time.time()))
    b.eval("function() greg.loc = { X = 3000, Y = 3000, Z = 90 } end")()

    procs.append(subprocess.Popen([relay_bin, "-dir", str(mod), "-host", "-port", "17801",
                                   "-password", "secret", "-copy", "A", "-name", "host"],
                                  stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True))
    time.sleep(0.3)
    procs.append(subprocess.Popen([relay_bin, "-dir", str(mod), "-join", "127.0.0.1", "-port", "17801",
                                   "-password", "secret", "-copy", "B", "-name", "client"],
                                  stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True))

    # 4 seconds of play: A moves 10 units each loop (20 loops/s)
    t_end = time.time() + 4
    i = 0
    while time.time() < t_end:
        i += 1
        a.eval(f"function() greg.loc = {{ X = {100 + 10 * i}, Y = 0, Z = 90 }}; "
               f"greg.vel = {{ X = 200, Y = 0, Z = 0 }} end")()
        tick([a, b], int(time.time()))
        time.sleep(0.05)
    last_x = 100 + 10 * i

    logb = log_of(mod, "B")
    loga = log_of(mod, "A")
    check("network relay found" in logb and "network relay found" in loga, "both copies find their relay")
    check("remote player 1 received through the relay" in logb, "B receives player 1 (host, copy A) from the network")
    check("remote player 2 received through the relay" in loga, "A receives player 2 (client, copy B) from the network")
    net_b = (mod / "net_in_B.txt").read_text() if (mod / "net_in_B.txt").exists() else ""
    x_got = float(net_b.split()[3]) if net_b.startswith("P1 ") else -1
    check(abs(x_got - last_x) <= 60, f"position of A received by B is up to date (got {x_got:.0f}, sent {last_x})")
    check("ERROR" not in loga + logb, "no Lua error")
finally:
    for p in procs:
        if p.poll() is None:
            p.send_signal(2)
    for p in procs:
        try:
            out, _ = p.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            p.kill()
            out, _ = p.communicate()
    shutil.rmtree(work, ignore_errors=True)

print()
if failures:
    print(f"{len(failures)} failure(s)")
    sys.exit(1)
print("End to end: all checks pass.")
