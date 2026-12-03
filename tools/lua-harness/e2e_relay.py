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
    # A hosts, B has not joined: nobody sees anybody (test of 03/12, 19 h)
    t_end = time.time() + 2.5
    while time.time() < t_end:
        tick([a, b], int(time.time()))
        time.sleep(0.05)
    check(a.eval("n_valid()") == 0 and b.eval("n_valid()") == 0,
          "A hosts, B not joined yet: no puppet on either side")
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
    def pair(x):
        return x.eval("#puppets('RIG_Gregory_') + #puppets('RIG_Glamrock_Freddy')")

    def chicas(x):
        return x.eval("#puppets('RIG_Glamrock_Chica')")

    check(pair(a) == 2 and pair(b) == 2, "each copy shows the pair of the other player")
    # step 3: the host's Chica goes through the real relays (message type 11)
    check(chicas(b) == 1 and chicas(a) == 0, "the client shows the host's Chica, the host shows none")
    check(b.eval("mock_brain.running") is False and b.eval("seeker.bHidden") is True
          and a.eval("mock_brain.running") is True and a.eval("seeker.bHidden") is False,
          "the client's own Chica is paused and hidden, the host's keeps its AI")

    def play(seconds, instances, step=[i]):
        t_end = time.time() + seconds
        while time.time() < t_end:
            step[0] += 1
            a.eval(f"function() greg.loc = {{ X = {100 + 10 * step[0]}, Y = 0, Z = 90 }} end")()
            tick(instances, int(time.time()))
            time.sleep(0.05)

    def wait_until(cond, seconds, instances):
        t0 = time.time()
        while time.time() - t0 < seconds:
            play(0.1, instances)
            if cond():
                return time.time() - t0
        return None

    # B leaves with "Stop" in its launcher (its relay stops) while both games keep
    # running on this PC: both sides remove the pair, and B must not fall back on
    # copy A's file (that made the puppet stay in the game test of 03/12)
    before_b = len(log_of(mod, "B"))
    procs[1].send_signal(2)
    procs[1].wait(timeout=5)
    gone = wait_until(lambda: a.eval("n_valid()") == 0 and b.eval("n_valid()") == 0, 6, [a, b])
    check(gone is not None, f"B stops its relay: pairs removed on both sides ({gone or 0:.1f} s)")
    play(3, [a, b])
    tail_b = log_of(mod, "B")[before_b:]
    check(b.eval("n_valid()") == 0 and "copy A: making its puppets" not in tail_b,
          "B does not show copy A again from its file after leaving")
    check(b.eval("mock_brain.running") is True and b.eval("seeker.bHidden") is False
          and not (mod / "anims_in_B.txt").exists(),
          "B left: its own Chica is given back, anims_in_B.txt removed")

    # B joins again: the pairs come back
    procs[1] = subprocess.Popen([relay_bin, "-dir", str(mod), "-join", "127.0.0.1", "-port", "17801",
                                 "-password", "secret", "-copy", "B", "-name", "client"],
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    back = wait_until(lambda: pair(a) == 2 and pair(b) == 2 and chicas(b) == 1, 8, [a, b])
    check(back is not None, f"B joins again: pairs and the host's Chica back ({back or 0:.1f} s)")

    # B's game closes while its relay keeps running: A removes the frozen pair
    gone = wait_until(lambda: a.eval("n_valid()") == 0, 8, [a])
    check(gone is not None and gone <= 5, f"B's game closed: its pair removed in A ({gone or 0:.1f} s)")
    check("ERROR" not in log_of(mod, "A") + log_of(mod, "B"), "no Lua error")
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
