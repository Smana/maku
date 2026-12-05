# SPDX-License-Identifier: Apache-2.0
# The skill scan pod's init container (T4-1), run with the scan's own image as
#   python3 -I -c <this> <seconds> <resolv.conf>:<port> <host:port>...
# A CNI may enforce the deny policy seconds after the pod starts, so the scanner waits until egress
# is seen blocked. The targets: the API server (KUBERNETES_SERVICE_HOST, at KUBERNETES_SERVICE_PORT
# or 443), the first nameserver of <resolv.conf> at <port> over TCP (no file or no nameserver line:
# skipped), and every <host:port>. A round tries them all in parallel, CONNECT seconds each, and
# rounds start at least GAP seconds apart. A target is blocked when its connection is refused, finds
# no route or times out; any other error is not taken as blocked. The probe exits 0 after two
# consecutive rounds that saw every target blocked. No round starts past <seconds>, so it ends within
# <seconds> + CONNECT otherwise: 1 when the rounds did not get there, 2 when the API server's address
# is unknown. Either fails the Job and the scan posts job_failed. It proves these targets blocked,
# not every address: a policy that allows anything else is not seen.
import errno
import os
import socket
import sys
import threading
import time

CONNECT = 3.0  # covers the SYN retransmits at 1 s and 3 s
GAP = 2.0
BLOCKED = {errno.ECONNREFUSED, errno.EHOSTUNREACH, errno.ENETUNREACH, errno.ETIMEDOUT, errno.EPERM, errno.EACCES}


def blocked(host, port):
    try:
        socket.create_connection((host, port), timeout=CONNECT).close()
    except TimeoutError:
        return True
    except OSError as e:
        return e.errno in BLOCKED
    return False


def nameserver(path):
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                fields = line.split()
                if len(fields) >= 2 and fields[0] == "nameserver":
                    return fields[1]
    except OSError:
        pass
    return None


def reached(targets):
    """Returns the targets one parallel round did not see blocked."""
    seen = [False] * len(targets)

    def one(i):
        seen[i] = blocked(*targets[i])

    threads = [threading.Thread(target=one, args=(i,)) for i in range(len(targets))]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    return [f"{h}:{p}" for (h, p), b in zip(targets, seen) if not b]


def main(argv):
    deadline = time.monotonic() + float(argv[1])
    host = os.environ.get("KUBERNETES_SERVICE_HOST", "")
    if not host:
        print("egress probe: KUBERNETES_SERVICE_HOST is unset", file=sys.stderr)
        return 2
    targets = [(host, int(os.environ.get("KUBERNETES_SERVICE_PORT") or 443))]
    path, _, port = argv[2].rpartition(":")
    ns = nameserver(path)
    if ns:
        targets.append((ns, int(port)))
    for t in argv[3:]:
        h, _, p = t.rpartition(":")
        targets.append((h.strip("[]"), int(p)))
    streak = 0
    while True:
        start = time.monotonic()
        still = reached(targets)
        streak = 0 if still else streak + 1
        if streak >= 2:
            print("egress probe: egress blocked in two consecutive rounds")
            return 0
        wake = start + GAP
        if max(time.monotonic(), wake) >= deadline:
            why = "egress still open to " + ", ".join(still) if still else "no second blocked round before the deadline"
            print("egress probe: " + why, file=sys.stderr)
            return 1
        time.sleep(max(wake - time.monotonic(), 0))


sys.exit(main(sys.argv))
