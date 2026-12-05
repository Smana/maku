# SPDX-License-Identifier: Apache-2.0
# The skill scan pod's init container (T4-1), run as `python3 -I -c <this> <seconds> <host:port>...`
# with the scan's own image. A CNI may enforce the deny policy seconds after the pod starts, so the
# scanner waits until egress is seen refused: this exits 0 once a connection to the API server
# (KUBERNETES_SERVICE_HOST, KUBERNETES_SERVICE_PORT or 443) and to every argument fails, refused or
# timed out, in the same round. One still connecting at the deadline exits 1, and an unknown API
# server address exits 2: the Job fails and the scan posts job_failed, never an unisolated result.
import os
import socket
import sys
import time


def connects(host, port, timeout):
    try:
        socket.create_connection((host, port), timeout=timeout).close()
    except OSError:
        return False
    return True


def main(argv):
    deadline = time.monotonic() + float(argv[1])
    host = os.environ.get("KUBERNETES_SERVICE_HOST", "")
    if not host:
        print("egress probe: KUBERNETES_SERVICE_HOST is unset", file=sys.stderr)
        return 2
    targets = [(host, int(os.environ.get("KUBERNETES_SERVICE_PORT") or 443))]
    for t in argv[2:]:
        h, _, p = t.rpartition(":")
        targets.append((h.strip("[]"), int(p)))
    while True:
        left = deadline - time.monotonic()
        reached = [f"{h}:{p}" for h, p in targets if connects(h, p, min(1.0, max(left, 0.1)))]
        if not reached:
            print("egress probe: egress refused")
            return 0
        if time.monotonic() >= deadline:
            print("egress probe: egress still open to " + ", ".join(reached), file=sys.stderr)
            return 1
        time.sleep(min(1.0, max(deadline - time.monotonic(), 0)))


sys.exit(main(sys.argv))
