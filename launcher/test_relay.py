"""
Integration tests of the relay (the launcher built for Linux) over local UDP.
Uses the English flags; the French ones (-heberger, -rejoindre...) still work
and are covered by test_interop.py.

Usage: python test_relay.py path/to/launcher_linux
"""
import os
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

BIN = sys.argv[1]
failures = []


def check(cond, label):
    print(("OK   " if cond else "FAIL ") + " " + label)
    if not cond:
        failures.append(label)


def make_mod_dir(root, name):
    d = Path(root) / name
    (d / "Scripts").mkdir(parents=True)
    (d / "Scripts" / "main.lua").write_text("-- fake mod\n")
    return d


def line(seq, x):
    # bridge line format (v0.6.3): 18 fields
    return f"{seq} G {x:.1f} 100.0 90.0 0.0 90.0 150.0 0.0 0 - - - - - - - -"


def write_bridge(d, inst, seq, x):
    (d / f"bridge_{inst}.txt").write_text(line(seq, x) + "\n")


def read(d, name):
    p = d / name
    return p.read_text() if p.exists() else ""


def start(args, d):
    return subprocess.Popen([BIN, "-dir", str(d)] + args,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)


def stop(*procs):
    for p in procs:
        if p.poll() is None:
            p.send_signal(2)  # Ctrl+C
    out = []
    for p in procs:
        try:
            o, _ = p.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            p.kill()
            o, _ = p.communicate()
        out.append(o)
    return out


def wait_for(fn, timeout=4.0):
    t0 = time.time()
    while time.time() - t0 < timeout:
        if fn():
            return True
        time.sleep(0.05)
    return False


root = tempfile.mkdtemp(prefix="relay_test_")
try:
    # 1. One PC: host linked to A, client linked to B, same folder
    d = make_mod_dir(root, "one_pc")
    write_bridge(d, "A", 1, 10)
    write_bridge(d, "B", 1, 20)
    h = start(["-host", "-port", "17777", "-password", "secret", "-copy", "A", "-name", "host"], d)
    time.sleep(0.3)
    c = start(["-join", "127.0.0.1", "-port", "17777", "-password", "secret", "-copy", "B", "-name", "client"], d)
    ok = wait_for(lambda: "P1 " in read(d, "net_in_B.txt") and "P2 " in read(d, "net_in_A.txt"))
    check(ok, "one PC: each copy receives the line of the other")
    check(read(d, "net_in_B.txt").startswith("P1 " + line(1, 10)), "one PC: B receives exactly the line of A (player 1)")
    check(read(d, "net_in_A.txt").startswith("P2 " + line(1, 20)), "one PC: A receives exactly the line of B (player 2)")
    check(read(d, "relais_A.txt").split()[1] == "hote" and read(d, "relais_B.txt").split()[1] == "client",
          "relay heartbeats written (words hote/client are read by the mod)")
    # steady updates: 20 new positions of A
    t0 = time.time()
    for i in range(2, 22):
        write_bridge(d, "A", i, 10 + i)
        time.sleep(0.05)
    ok = wait_for(lambda: read(d, "net_in_B.txt").startswith("P1 " + line(21, 31)), 2)
    check(ok, f"one PC: last position of A arrived ({time.time() - t0:.2f} s for 20 sends)")
    # file to file latency
    write_bridge(d, "A", 99, 999)
    t1 = time.time()
    wait_for(lambda: read(d, "net_in_B.txt").startswith("P1 " + line(99, 999)), 2)
    lat = (time.time() - t1) * 1000
    check(lat < 120, f"one PC: file to file latency {lat:.0f} ms (< 120 ms)")
    # incomplete line (being written): ignored
    (d / "bridge_A.txt").write_text("100 G 1.0 2.0")
    time.sleep(0.2)
    check(read(d, "net_in_B.txt").startswith("P1 " + line(99, 999)), "incomplete line ignored")
    oc, oh = stop(c, h)
    check("Connected to the host. You are player 2." in oc, "client: connection message")
    check("Player 2 joined: client" in oh, "host: join message")
    check(not (d / "relais_A.txt").exists() and not (d / "net_in_B.txt").exists(),
          "clean stop: relay files deleted")

    # 2. Wrong password
    d2 = make_mod_dir(root, "mdp")
    write_bridge(d2, "A", 1, 10)
    write_bridge(d2, "B", 1, 20)
    h = start(["-host", "-port", "17778", "-password", "secret", "-copy", "A"], d2)
    time.sleep(0.3)
    c = start(["-join", "127.0.0.1", "-port", "17778", "-password", "faux!", "-copy", "B"], d2)
    time.sleep(1.5)
    check(read(d2, "net_in_B.txt").strip() == "" and read(d2, "net_in_A.txt").strip() == "",
          "wrong password: no position exchanged")
    oc, oh = stop(c, h)
    check("Refused by the host: wrong password" in oc, "client told about the wrong password")
    check("Wrong password from 127.0.0.1" in oh, "host: attempt logged")

    # 3. Two PCs (separate folders, copy A on both sides) + 3rd player
    pc1, pc2, pc3 = make_mod_dir(root, "pc1"), make_mod_dir(root, "pc2"), make_mod_dir(root, "pc3")
    write_bridge(pc1, "A", 1, 100)
    write_bridge(pc2, "A", 1, 200)
    write_bridge(pc3, "A", 1, 300)
    h = start(["-host", "-port", "17779", "-password", "secret"], pc1)
    time.sleep(0.3)
    c2 = start(["-join", "127.0.0.1", "-port", "17779", "-password", "secret", "-name", "pc2"], pc2)
    c3 = start(["-join", "127.0.0.1", "-port", "17779", "-password", "secret", "-name", "pc3"], pc3)
    ok = wait_for(lambda: read(pc1, "net_in_A.txt").count("\n") == 2 and read(pc2, "net_in_A.txt").count("\n") == 2
                  and read(pc3, "net_in_A.txt").count("\n") == 2)
    check(ok, "3 players: each receives the 2 others")
    n1 = read(pc1, "net_in_A.txt")
    check(line(1, 200) in n1 and line(1, 300) in n1, "host: lines of both clients")
    n2 = read(pc2, "net_in_A.txt")
    check(line(1, 100) in n2 and line(1, 300) in n2, "client 2: lines of the host and of client 3 (relayed)")
    # client 3 leaves: it disappears for the others
    stop(c3)
    ok = wait_for(lambda: read(pc2, "net_in_A.txt").count("\n") == 1 and read(pc1, "net_in_A.txt").count("\n") == 1, 1)
    check(ok, "a player leaves: removed for the others in less than a second")
    # the host goes down: the client loses the connection, then reconnects
    stop(h)
    time.sleep(6)
    oc2_partial = ""
    h = start(["-host", "-port", "17779", "-password", "secret"], pc1)
    ok = wait_for(lambda: "P1 " in read(pc2, "net_in_A.txt"), 6)
    check(ok, "automatic reconnection after the host restarts")
    oc2, oh = stop(c2, h)
    check("Connection to the host lost" in oc2 or "Player 2 joined" in oh, "loss and recovery logged")

    # 4. Stop by SIGTERM (on Windows: the close button of the console): BYE sent
    d4 = make_mod_dir(root, "sigterm")
    write_bridge(d4, "A", 1, 10)
    write_bridge(d4, "B", 1, 20)
    h = start(["-host", "-port", "17780", "-password", "secret", "-copy", "A"], d4)
    time.sleep(0.3)
    c = start(["-join", "127.0.0.1", "-port", "17780", "-password", "secret", "-copy", "B", "-name", "client"], d4)
    check(wait_for(lambda: "P2 " in read(d4, "net_in_A.txt")), "SIGTERM: client connected")
    c.send_signal(15)
    ok = wait_for(lambda: "P2 " not in read(d4, "net_in_A.txt"), 1.5)
    check(ok, "SIGTERM: client removed by the host in less than 1.5 s (BYE sent)")
    oc, = stop(c)
    check("Relay stopped." in oc and not (d4 / "relais_B.txt").exists(), "SIGTERM: clean stop, files deleted")
    stop(h)

    # 5. Solo test: 3 ghosts, no network
    d5 = make_mod_dir(root, "ghosts")
    g = start(["-ghosts", "3", "-copy", "A"], d5)
    for i in range(1, 110):  # 5.5 s of movement, 20 positions per second
        write_bridge(d5, "A", i, 10.0 * i)
        time.sleep(0.05)
    net = read(d5, "net_in_A.txt").strip().split("\n")
    check(len(net) == 3 and [l[:3] for l in net] == ["P2 ", "P3 ", "P4 "], f"3 ghosts in net_in ({len(net)} lines)")
    xs = [float(l.split()[3]) for l in net if len(l.split()) > 3]
    last = 10.0 * 109
    # ghost n: position from 1.5 s x n ago (20 positions/s -> 300 units x n), shifted by 120 x n
    ok = len(xs) == 3 and all(abs(xs[n] - (last - 300 * (n + 1) + 120 * (n + 1))) < 60 for n in range(3))
    check(ok, f"delay and shift of the ghosts ({', '.join(f'{x:.0f}' for x in xs)})")
    check(read(d5, "relais_A.txt").split()[1] == "solo", "heartbeat in solo mode")
    og, = stop(g)
    check("Solo test: 3 ghost player(s)" in og and "Relay stopped." in og
          and not (d5 / "net_in_A.txt").exists(), "solo test: clean start and stop")
finally:
    shutil.rmtree(root, ignore_errors=True)

print()
if failures:
    print(f"{len(failures)} failure(s)")
    sys.exit(1)
print("All relay checks pass.")
