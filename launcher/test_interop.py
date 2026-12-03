"""
Compatibility between relay versions: launcher host / 0.1.0 (and 0.3.0) client and the other way,
plus a run of the launcher built with -race (no race reported).
The old relays only know the French flags (-dossier, -heberger, -rejoindre, -mdp,
-exemplaire, -nom), so this test uses them; the launcher accepts both.

Usage: python test_interop.py <launcher> <relay 0.1.0> <launcher built with -race> [<relay 0.3.0>]
Relay 0.1.0: go build from backup-v0.7.0/main.go + backup-relais-0.3.0/console_other.go + go.mod.
Relay 0.3.0: go build in backup-relais-0.3.0/.
"""
import subprocess, sys, tempfile, time, pathlib, shutil
NEW, OLD, RACE = sys.argv[1], sys.argv[2], sys.argv[3]
OLD03 = sys.argv[4] if len(sys.argv) > 4 else None
fails = []
def check(c, l):
    print(("OK   " if c else "FAIL ") + " " + l)
    if not c: fails.append(l)
def mk(root, n):
    d = pathlib.Path(root) / n; (d/"Scripts").mkdir(parents=True); (d/"Scripts"/"main.lua").write_text("--\n"); return d
def line(seq, x): return f"{seq} G {x:.1f} 100.0 90.0 0.0 90.0 150.0 0.0 0 - - - - - - - -"
def rd(d, n):
    p = d/n; return p.read_text() if p.exists() else ""
def start(b, args, d): return subprocess.Popen([b, "-dossier", str(d)] + args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
def stop(*ps):
    out = []
    for p in ps:
        if p.poll() is None: p.send_signal(2)
    for p in ps:
        o, _ = p.communicate(timeout=5); out.append((o, p.returncode))
    return out
def wait(fn, t=4):
    t0 = time.time()
    while time.time() - t0 < t:
        if fn(): return True
        time.sleep(0.05)
    return False
root = tempfile.mkdtemp()
try:
    pairs = [(NEW, OLD, "launcher host / 0.1.0 client", 17801), (OLD, NEW, "0.1.0 host / launcher client", 17802)]
    if OLD03:
        pairs += [(NEW, OLD03, "launcher host / 0.3.0 client", 17804), (OLD03, NEW, "0.3.0 host / launcher client", 17805)]
    for hb, cb, label, port in pairs:
        d = mk(root, str(port))
        (d/"bridge_A.txt").write_text(line(1, 10) + "\n"); (d/"bridge_B.txt").write_text(line(1, 20) + "\n")
        # a launcher host also sends its animatronics (type 11): old clients must ignore it
        (d/"anims_A.txt").write_text("A 1\n1 0 V 1200.0 300.0 0.0 -90.0 0.0 0.0\nE\n")
        h = start(hb, ["-heberger", "-port", str(port), "-mdp", "secret", "-exemplaire", "A"], d)
        time.sleep(0.3)
        c = start(cb, ["-rejoindre", "127.0.0.1", "-port", str(port), "-mdp", "secret", "-exemplaire", "B", "-nom", "c"], d)
        ok = wait(lambda: rd(d, "net_in_B.txt").startswith("P1 " + line(1, 10)) and rd(d, "net_in_A.txt").startswith("P2 " + line(1, 20)))
        check(ok, label + ": positions exchanged both ways")
        if hb == NEW:
            # old client: ignores type 11, keeps exchanging positions
            (d/"bridge_A.txt").write_text(line(2, 11) + "\n")
            check(wait(lambda: rd(d, "net_in_B.txt").startswith("P1 " + line(2, 11))) and not (d/"anims_in_B.txt").exists(),
                  label + ": old client ignores the animatronics (type 11)")
        stop(c)
        check(wait(lambda: "P2 " not in rd(d, "net_in_A.txt"), 1.5), label + ": client departure seen by the host")
        stop(h)
    # run with the -race build: no race reported
    d = mk(root, "race")
    (d/"bridge_A.txt").write_text(line(1, 10) + "\n"); (d/"bridge_B.txt").write_text(line(1, 20) + "\n")
    h = start(RACE, ["-heberger", "-port", "17803", "-mdp", "secret", "-exemplaire", "A"], d)
    time.sleep(0.3)
    c = start(RACE, ["-rejoindre", "127.0.0.1", "-port", "17803", "-mdp", "secret", "-exemplaire", "B"], d)
    wait(lambda: "P2 " in rd(d, "net_in_A.txt"))
    for i in range(2, 40):
        (d/"bridge_A.txt").write_text(line(i, 10 + i) + "\n"); (d/"bridge_B.txt").write_text(line(i, 20 + i) + "\n"); time.sleep(0.05)
    (oc, rc1), (oh, rc2) = stop(c, h)
    check("DATA RACE" not in oc + oh and rc1 == 0 and rc2 == 0, f"-race build: no race (codes {rc1}, {rc2})")
finally:
    shutil.rmtree(root, ignore_errors=True)
print("FAILURES:", len(fails))
sys.exit(1 if fails else 0)
