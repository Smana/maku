# SPDX-License-Identifier: Apache-2.0
"""Read and write dashboard JSON in its canonical form."""
import json
import os

DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "files", "dashboards")


def load(uid):
    with open(os.path.join(DIR, uid + ".json"), encoding="utf-8") as f:
        return json.load(f)


def save(uid, board):
    with open(os.path.join(DIR, uid + ".json"), "w", encoding="utf-8") as f:
        f.write(json.dumps(board, indent=2, ensure_ascii=False) + "\n")


def panels(board):
    """Every panel, rows and their children included."""
    for p in board.get("panels", []):
        yield p
        yield from p.get("panels", [])


def panel(board, title):
    """The one panel with this title."""
    found = [p for p in panels(board) if p.get("title") == title]
    if len(found) != 1:
        raise SystemExit(f"{board['uid']}: {len(found)} panels titled {title!r}, want 1")
    return found[0]


def next_id(board):
    return max(p.get("id", 0) for p in panels(board)) + 1
