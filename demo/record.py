#!/usr/bin/env python3
"""Record a command in a pty as an asciicast v2 file.

Standard library only, so CI needs no extra packages. The output is exactly
what the command printed, with real timestamps; nothing is edited.
Usage: record.py -o demo.cast -- bash demo/breakout.sh
"""
import argparse, json, os, pty, select, struct, fcntl, termios, time, sys

ap = argparse.ArgumentParser(); ap.add_argument("-o", required=True)
ap.add_argument("--cols", type=int, default=96); ap.add_argument("--rows", type=int, default=32)
ap.add_argument("cmd", nargs=argparse.REMAINDER); a = ap.parse_args()
cmd = a.cmd[1:] if a.cmd[:1] == ["--"] else a.cmd
pid, fd = pty.fork()
if pid == 0:
    os.environ.update(TERM="xterm-256color", COLUMNS=str(a.cols), LINES=str(a.rows))
    os.execvp(cmd[0], cmd)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", a.rows, a.cols, 0, 0))
start = time.monotonic(); events = []
while True:
    try: r, _, _ = select.select([fd], [], [], 0.2)
    except OSError: break
    if fd in r:
        try: data = os.read(fd, 65536)
        except OSError: break
        if not data: break
        sys.stdout.buffer.write(data); sys.stdout.buffer.flush()
        events.append([round(time.monotonic() - start, 3), "o", data.decode("utf-8", "replace")])
    done, status = os.waitpid(pid, os.WNOHANG)
    if done and not r: break
try: _, status = os.waitpid(pid, 0)
except ChildProcessError: status = 0
with open(a.o, "w") as f:
    f.write(json.dumps({"version": 2, "width": a.cols, "height": a.rows,
                        "timestamp": int(time.time()), "env": {"TERM": "xterm-256color"}}) + "\n")
    for e in events: f.write(json.dumps(e) + "\n")
sys.exit(os.waitstatus_to_exitcode(status) if status else 0)
