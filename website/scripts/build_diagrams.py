#!/usr/bin/env python3
# /// script
# requires-python = ">=3.11"
# dependencies = ["fonttools[woff]==4.69.1"]
# ///
"""Build editable Ogenki draw.io diagrams and their SVG exports from website Mermaid blocks.

`--export-only` (`task site:diagrams`) re-exports the committed .drawio sources to SVG, then
rewrites each page's alt text from its .drawio; it needs the draw.io desktop CLI. A full build converts the Mermaid blocks still in website/content:
draw.io imports each block, Graphviz `dot` lays out flowcharts and state diagrams from label
sizes measured with the site's own fonts, and sequence and ER diagrams keep the import's layout.
Run either through `uv run`, which brings fontTools for the measurement and the font subsets.
"""

from __future__ import annotations

import argparse
import base64
import html
import io
import json
import math
import os
import re
import shutil
import subprocess
import tempfile
import xml.etree.ElementTree as ET
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CONTENT = ROOT / "website/content"
OUTPUT = ROOT / "website/static/images/diagrams"
FONT_DIR = ROOT / "web/src/assets/fonts"
FONTS = {
    "Inter": "Inter-Variable.woff2",
    "Space Grotesk": "SpaceGrotesk-Variable.woff2",
    "JetBrains Mono": "JetBrainsMono-Variable.woff2",
}
MERMAID = re.compile(r"```mermaid\n(.*?)\n```", re.DOTALL)

# Card typography: (family, weight, size, line height), shared by the markup and the measurement.
TITLE = ("Space Grotesk", 700, 17.0, 1.25)
BODY = ("Inter", 400, 15.0, 1.4)
EDGE = ("Inter", 400, 12.0, 1.25)
CLUSTER = ("Space Grotesk", 700, 16.0, 1.2)
CARD_TEXT_MAX = 300.0
EDGE_TEXT_MAX = 170.0
CARD_PAD_X = 16.0
CARD_PAD_Y = 14.0
ICON_SIZE = 24.0
ICON_X = 12.0
ICON_GAP = 10.0
# A left-to-right layout wider than this is also laid out top to bottom, and the narrower one kept.
MAX_WIDTH = 1150.0


@dataclass
class Diagram:
    slug: str
    title: str
    source: str
    page: Path | None = None
    match: re.Match[str] | None = None
    kind: str = "flow"


EXTRA = [
    Diagram(
        "agent-factory-overview",
        "Maku: one task, end to end",
        '''flowchart LR
  human["Maintainer<br/>labels · steers · reviews"] --> gh["GitHub<br/>issue · pull request"]
  gh -->|"labels issue"| factory["maku-factory<br/>issue → task · scoped git token"]
  factory -->|"starts run"| sandbox
  factory -->|"opens"| room["Room · maku-broker<br/>shared log · watch · steer"]
  human -->|"watches · steers"| room
  subgraph sandbox["Agent Substrate (gVisor / microVM)"]
    agent["Coding agent<br/>OpenCode · OpenHands"]
    bridge["maku-bridge<br/>redacted events · steering"]
    agent --> bridge
  end
  bridge <-->|"events · steering"| room
  agent -->|"every call"| gateway["agentgateway<br/>per-run identity · budgets"]
  gateway --> models["Models<br/>Claude · GLM · Kimi · Mistral · Gemini"]
  agent -->|"pushes branch · opens PR"| gh
  agent -.->|"traces · logs · metrics"| obs["Observability<br/>Victoria stack · Grafana"]
''',
        kind="custom",
    ),
    Diagram(
        "landing-trust-boundary",
        "Composable stack: controls outside the sandbox",
        '''flowchart LR
  intake["Intake<br/>MCP · Slack · GitHub<br/>factory/ready"] --> factory["maku-factory<br/>triage · role tokens<br/>kill switch · budgets"]
  factory -->|"scoped per-run token"| sandbox
  subgraph sandbox["Untrusted · Agent Substrate (gVisor / microVM)"]
    harness["Agent harness<br/>default-deny egress · agent/** branch"]
    bridge["maku-bridge sidecar<br/>redacted event stream · steering"]
    harness --> bridge
  end
  harness -->|"every model request"| gateway["agentgateway<br/>per-run JWT · data classes · USD caps"]
  bridge -->|"immutable events"| broker["maku-broker · PostgreSQL RLS<br/>room log · watch · steer · approve"]
  harness -->|"pull request"| gate["MergePolicy gate · Merger App<br/>shadow replay · reviewer verdict · required CI<br/>daily cap · post-merge revert breaker"]
''',
        kind="custom",
    ),
]


def run_drawio(args: list[str], binary: str, quiet: bool = False, timeout: float | None = None) -> None:
    command = [binary, "--no-sandbox", *args]
    if not os.environ.get("DISPLAY") and not os.environ.get("WAYLAND_DISPLAY"):
        xvfb = shutil.which("xvfb-run")
        if xvfb and binary.endswith("/drawio"):
            command = [xvfb, "-a", *command]
    env = os.environ.copy()
    env.setdefault("ELECTRON_DISABLE_GPU", "1")
    try:
        result = subprocess.run(command, cwd=ROOT, env=env, capture_output=quiet, text=quiet, timeout=timeout)
    except subprocess.TimeoutExpired as error:
        raise subprocess.CalledProcessError(124, command) from error
    if result.returncode:
        if quiet:
            print(result.stdout, end="")
            print(result.stderr, end="")
        raise subprocess.CalledProcessError(result.returncode, command)


# ── Styles ────────────────────────────────────────────────────────────────────


def style_parts(cell: ET.Element) -> dict[str, str | None]:
    """A cell's style as an ordered dict; a bare token such as `rhombus` or `ellipse` maps to None."""
    result: dict[str, str | None] = {}
    for part in cell.get("style", "").split(";"):
        if not part:
            continue
        if "=" in part:
            key, value = part.split("=", 1)
            result[key] = value
        else:
            result[part] = None
    return result


def write_style(cell: ET.Element, parts: dict[str, str | None]) -> None:
    cell.set("style", "".join(key + ";" if value is None else f"{key}={value};" for key, value in parts.items()))


def actual_style(cell: ET.Element, **updates: str | None) -> None:
    parts = style_parts(cell)
    parts.update(updates)
    write_style(cell, parts)


def drop_style(cell: ET.Element, *keys: str) -> None:
    parts = style_parts(cell)
    for key in keys:
        parts.pop(key, None)
    write_style(cell, parts)


def each_cell(root: ET.Element):
    parents = {child: parent for parent in root.iter() for child in parent}
    for element in root.iter():
        if element.tag == "UserObject":
            child = element.find("mxCell")
            if child is not None:
                yield element, child
        elif element.tag == "mxCell" and parents.get(element) is not None and parents[element].tag != "UserObject":
            yield element, element


def label_of(wrapper: ET.Element, cell: ET.Element) -> str:
    return wrapper.get("label", cell.get("value", ""))


def set_label(wrapper: ET.Element, cell: ET.Element, value: str) -> None:
    if wrapper is cell:
        cell.set("value", value)
    else:
        wrapper.set("label", value)
        wrapper.set("mermaidBaseValue", value)


def is_container(cell: ET.Element) -> bool:
    style = cell.get("style", "")
    return cell.get("vertex") == "1" and "verticalAlign=top" in style and "shape=umlFrame" not in style


def accent_for(label: str) -> tuple[str, str]:
    low = label.lower()
    if any(word in low for word in ["reject", "escalat", "failed", "stopped", "invalid", "deny", "blocked"]):
        return "#965800", "#fff7e6"
    if any(word in low for word in ["done", "merged", "approved", "success", "verified", "green", "complete"]):
        return "#11795a", "#e9f8f1"
    if any(word in low for word in ["human", "maintainer", "user", "writer", "reviewer"]):
        return "#c2306f", "#fff0f6"
    if any(word in low for word in ["policy", "decision", "gate", "cap", "budget", "class", "tier"]):
        return "#6a4bd8", "#f1edff"
    return "#1d63b0", "#fdfdff"


def escape_plain_labels(root: ET.Element) -> None:
    """The Mermaid import keeps plain-text labels on html=1 cells: escape them, or `<task>` vanishes."""
    for wrapper, cell in each_cell(root):
        label = label_of(wrapper, cell)
        if label and "data-ogenki" not in label and any(char in label for char in "<>&"):
            # An entity the Mermaid source already wrote (`&lt;name&gt;`) stays as it is.
            escaped = re.sub(r"&(?!#?\w+;)", "&amp;", label).replace("<", "&lt;").replace(">", "&gt;")
            set_label(wrapper, cell, escaped)


def prepare_styles(path: Path, kind: str) -> None:
    """Restyle an imported diagram in Ogenki colours and fonts; geometry is the layout's business."""
    tree = ET.parse(path)
    escape_plain_labels(tree.getroot())
    for wrapper, cell in each_cell(tree.getroot()):
        if cell.get("vertex") != "1":
            continue
        style = cell.get("style", "")
        mid = wrapper.get("mermaidId", "")
        if "shape=umlLifeline" in style:
            actual_style(
                cell, fillColor="#eef0fa", strokeColor="#6a4bd8", lifelineColor="#6a4bd8", fontColor="#12163a",
                fontFamily="Space Grotesk", fontSize="14", fontStyle="1", strokeWidth="1.5",
            )
        elif "shape=umlFrame" in style:
            actual_style(
                cell, fillColor="#eceef8", strokeColor="#9aa0c4", fontColor="#12163a", fontFamily="Space Grotesk",
                fontSize="13", fontStyle="1", strokeWidth="1.25",
            )
        elif mid.startswith("n:") and "verticalAlign=top" in style:
            actual_style(
                cell, fillColor="#eceef8", strokeColor="#b9bfdc", fontColor="#12163a", fontFamily="Space Grotesk",
                fontSize="16", fontStyle="1", strokeWidth="1.25", rounded="1", arcSize="14", absoluteArcSize="1",
                spacingTop="8",
            )
        elif mid.startswith("n:") and "ellipse" in style and not label_of(wrapper, cell):
            # A state diagram's start (filled) and end (ringed) points.
            start = mid.endswith("_start")
            actual_style(cell, fillColor="#545b85" if start else "#fdfdff", strokeColor="#545b85", strokeWidth="1.5", centerColor="#545b85")
        elif mid.startswith("n:") and kind in {"flow", "state", "custom"}:
            accent, fill = accent_for(label_of(wrapper, cell))
            actual_style(cell, fillColor=fill, strokeColor=accent, fontColor="#12163a", fontFamily="Inter", strokeWidth="1.5", shadow="0")
            if not any(shape in style for shape in ["ellipse", "rhombus", "shape="]):
                actual_style(cell, rounded="1", arcSize="10", absoluteArcSize="1")
        elif mid.startswith("n:"):
            accent, fill = accent_for(label_of(wrapper, cell))
            actual_style(cell, fillColor=fill, strokeColor=accent, fontColor="#12163a", fontFamily="Inter", strokeWidth="1.25")
        else:
            actual_style(cell, fontColor="#12163a", fontFamily="Inter")
        if kind in {"sequence", "er"} and "shape=umlLifeline" not in style:
            # Inter runs wider than Mermaid's font, and these layouts keep Mermaid's sizes.
            actual_style(cell, fontSize="14")
        elif "text" in style_parts(cell) and "fontSize" not in style:
            actual_style(cell, fontSize="14")
        if "shape=line" in style:
            actual_style(cell, strokeColor="#9aa0c4")
    for _, cell in each_cell(tree.getroot()):
        if cell.get("edge") == "1":
            actual_style(
                cell, strokeColor="#545b85", fontColor="#545b85", fontFamily="Inter", fontSize="12", strokeWidth="1.5",
                labelBackgroundColor="#fdfdff", html="1",
            )
            if kind in {"flow", "state", "custom"}:
                # The layout gives each label its measured width; a sequence message keeps one line.
                actual_style(cell, whiteSpace="wrap")
    tree.write(path, encoding="utf-8", xml_declaration=True)


# ── Text measurement ──────────────────────────────────────────────────────────


@lru_cache(maxsize=None)
def advances(family: str, weight: int) -> tuple[dict[int, float], float]:
    from fontTools.ttLib import TTFont
    from fontTools.varLib import instancer

    font = TTFont(FONT_DIR / FONTS[family])
    if "fvar" in font:
        font = instancer.instantiateVariableFont(font, {"wght": weight})
    units = font["head"].unitsPerEm
    metrics = font["hmtx"].metrics
    table = {codepoint: metrics[glyph][0] / units for codepoint, glyph in font.getBestCmap().items()}
    return table, table.get(ord("M"), 0.6)


def text_width(text: str, family: str, weight: int, size: float) -> float:
    table, fallback = advances(family, weight)
    return sum(table.get(ord(char), fallback) for char in text) * size * 1.02


def wrap_line(text: str, family: str, weight: int, size: float, limit: float) -> list[str]:
    lines: list[str] = []
    current = ""
    for word in text.split(" "):
        candidate = f"{current} {word}" if current else word
        if current and text_width(candidate, family, weight, size) > limit:
            lines.append(current)
            current = word
        else:
            current = candidate
    lines.append(current)
    return lines


def plain_lines(label: str) -> list[str]:
    """The visible lines of a stored label: unescaped, tags stripped, one entry per line break."""
    value = re.sub(r"<br\s*/?>|</div>", "\n", label)
    value = html.unescape(re.sub(r"<[^>]+>", "", value))
    return [re.sub(r"\s+", " ", line).strip() for line in value.split("\n") if line.strip()]


def measure(lines: list[str], fonts: list[tuple[str, int, float, float]], limit: float) -> tuple[float, float]:
    width = 0.0
    height = 0.0
    for line, (family, weight, size, leading) in zip(lines, fonts):
        wrapped = wrap_line(line, family, weight, size, limit)
        width = max([width, *(text_width(part, family, weight, size) for part in wrapped)])
        height += len(wrapped) * size * leading
    return width, height


# ── Icons ─────────────────────────────────────────────────────────────────────


def load_icons() -> dict[str, str]:
    ET.register_namespace("", "http://www.w3.org/2000/svg")
    icons: dict[str, str] = {}
    for name in ["factory", "github", "chart", "eye", "search", "tools", "person", "shield", "checklist", "cluster", "cube", "tag", "key", "branch", "scale", "scope", "brain"]:
        source = ROOT / f"website/motion/assets/icons/glyphs/{name}.svg"
        root = ET.fromstring(source.read_bytes())
        for parent in root.iter():
            for child in list(parent):
                if child.tag.endswith("metadata"):
                    parent.remove(child)
        data = ET.tostring(root, encoding="utf-8").replace(b"currentColor", b"#1d63b0")
        icons[name] = "data:image/svg+xml;base64," + base64.b64encode(data).decode()
    mark = (ROOT / "docs/assets/brand/svg/maku-mark-light.svg").read_bytes()
    icons["maku"] = "data:image/svg+xml;base64," + base64.b64encode(mark).decode()
    for source in (ROOT / "website/static/images/diagrams/icons").glob("*.png"):
        icons[source.stem] = "data:image/png;base64," + base64.b64encode(source.read_bytes()).decode()
    return icons


ICON_RULES = [
    (["github"], "gh"),
    (["claude", "anthropic"], "claude"),
    (["kimi", "moonshot"], "kimi"),
    (["mistral"], "mistral"),
    (["gemini", "vertex"], "gemini"),
    (["z.ai", "glm"], "zai"),
    (["gvisor"], "gvisor"),
    (["grafana", "victoria", "observability"], "obs"),
    (["agentgateway", "model gateway", "gateway"], "gw"),
    (["opencode", "harness", "coding agent"], "opencode"),
    (["openhands"], "agent"),
    (["maku", "factory", "broker", "room", "task"], "maku"),
    (["issue", "pull request", "branch", "merge", "commit"], "branch"),
    (["kubernetes", "cluster", "pod", "sandbox", "agentrun"], "cluster"),
    (["human", "maintainer", "user", "writer", "author"], "person"),
    (["token", "identity", "oidc", "jwt", "key"], "key"),
    (["policy", "approval", "approve", "security", "gate"], "shield"),
    (["check", "ci", "verdict", "review"], "checklist"),
    (["budget", "cost", "meter", "price", "usd"], "chart"),
    (["config", "cli", "terminal", "tool", "slack"], "tools"),
    (["search", "find", "scan"], "search"),
    (["watch", "event", "stream"], "eye"),
    (["model", "agent", "planner", "classifier"], "brain"),
    (["database", "postgres", "cnpg", "store"], "cube"),
]


def choose_icon(label: str, icons: dict[str, str]) -> str | None:
    """An icon only when a whole word of the visible label names one: there is no catch-all."""
    low = " ".join(plain_lines(label)).lower()
    for words, name in ICON_RULES:
        if name in icons and any(re.search(rf"(?<![a-z0-9]){re.escape(word)}s?(?![a-z0-9])", low) for word in words):
            return icons[name]
    return None


def drawio_image(data_uri: str) -> str:
    """draw.io splits styles on `;`: it reads SVG as `data:image/svg+xml,<base64>`, PNG with `;` escaped."""
    if data_uri.startswith("data:image/svg+xml;base64,"):
        return "data:image/svg+xml," + data_uri.split(",", 1)[1]
    return data_uri.replace(";", "%3B", 1)


def icon_cell(owner_id: str, image: str, x: float, y: float, size: float) -> ET.Element:
    cell = ET.Element(
        "mxCell",
        {
            "id": f"ogenki-icon-{owner_id}",
            "value": "",
            "style": f"shape=image;image={drawio_image(image)};imageAspect=0;aspect=fixed;pointerEvents=0;",
            "vertex": "1",
            "parent": owner_id,
        },
    )
    ET.SubElement(cell, "mxGeometry", {"x": f"{x:g}", "y": f"{y:g}", "width": f"{size:g}", "height": f"{size:g}", "as": "geometry"})
    return cell


def refresh_icons(path: Path, icons: dict[str, str]) -> None:
    """Pick up a changed icon file without a full rebuild."""
    tree = ET.parse(path)
    root = tree.getroot()
    icon_cells = {cell.get("id"): cell for cell in root.iter("mxCell") if cell.get("id", "").startswith("ogenki-icon-")}
    changed = False
    for wrapper, cell in each_cell(root):
        icon = icon_cells.get(f"ogenki-icon-{wrapper.get('id')}")
        image = choose_icon(label_of(wrapper, cell), icons) if icon is not None else None
        if icon is not None and image and style_parts(icon).get("image") != drawio_image(image):
            actual_style(icon, image=drawio_image(image))
            changed = True
    if changed:
        tree.write(path, encoding="utf-8", xml_declaration=True)


# ── Layout ────────────────────────────────────────────────────────────────────


def card_markup(lines: list[str], align: str) -> str:
    family, _, size, leading = TITLE
    title = (
        f'<div data-ogenki-title="true" style="font-family:{family};font-weight:700;font-size:{size:g}px;'
        f'line-height:{leading:g};text-align:{align}">{html.escape(lines[0], quote=False)}</div>'
    )
    if len(lines) == 1:
        return title
    family, _, size, leading = BODY
    body = "<br>".join(html.escape(line, quote=False) for line in lines[1:])
    return title + (
        f'<div style="font-family:{family};font-weight:400;font-size:{size:g}px;line-height:{leading:g};'
        f'text-align:{align}">{body}</div>'
    )


def fixed_label(width: float, height: float) -> str:
    """A Graphviz label that reserves exactly the room the draw.io label will take."""
    return (
        '<<TABLE BORDER="0" CELLPADDING="0" CELLSPACING="0"><TR>'
        f'<TD FIXEDSIZE="TRUE" WIDTH="{max(1, math.ceil(width))}" HEIGHT="{max(1, math.ceil(height))}"> </TD>'
        "</TR></TABLE>>"
    )


def size_cells(root: ET.Element, icons: dict[str, str]) -> tuple[dict[str, tuple[float, float]], dict[str, tuple[float, float]], dict[str, float]]:
    """Format and size every card, edge label and cluster title from its measured text."""
    boxes: dict[str, tuple[float, float]] = {}
    edge_labels: dict[str, tuple[float, float]] = {}
    cluster_titles: dict[str, float] = {}
    graph_root = root.find(".//root")
    assert graph_root is not None
    for wrapper, cell in list(each_cell(root)):
        cid = wrapper.get("id", "")
        lines = plain_lines(label_of(wrapper, cell))
        if cell.get("edge") == "1":
            if lines:
                width, height = measure(lines, [EDGE] * len(lines), EDGE_TEXT_MAX)
                edge_labels[cid] = (width + 8, height + 4)
                set_label(wrapper, cell, "<br>".join(html.escape(line, quote=False) for line in lines))
                actual_style(cell, labelWidth=f"{width + 8:.0f}", align="center")
            continue
        if cell.get("vertex") != "1" or not wrapper.get("mermaidId", "").startswith("n:"):
            continue
        if is_container(cell):
            title = lines[0] if lines else ""
            cluster_titles[cid] = text_width(title, *CLUSTER[:3]) + 32 if title else 0
            set_label(wrapper, cell, html.escape(title, quote=False))
            continue
        style = style_parts(cell)
        if not lines:
            boxes[cid] = (22, 22) if "ellipse" in style else (40, 40)
            continue
        shaped = any(key in style for key in ["rhombus", "ellipse", "shape"])
        icon = None if shaped else choose_icon(label_of(wrapper, cell), icons)
        width, height = measure(lines, [TITLE] + [BODY] * (len(lines) - 1), CARD_TEXT_MAX)
        left = right = CARD_PAD_X
        if icon:
            left += ICON_SIZE + ICON_GAP
        if "rhombus" in style:
            # A decision is a hexagon: a diamond would need twice the room for the same text.
            del style["rhombus"]
            write_style(cell, style)
            actual_style(cell, shape="hexagon", perimeter="hexagonPerimeter2", fixedSize="1", size="16", rounded="1", arcSize="10", absoluteArcSize="1")
            left = right = CARD_PAD_X + 14
        box_width = math.ceil(left + width + right + 6)
        box_height = math.ceil(max(56.0, height + 2 * CARD_PAD_Y))
        top = 0.0
        if style.get("shape") == "cylinder3":
            box_height += 20
            top = 16.0
        if "ellipse" in style:
            box_width, box_height = math.ceil(box_width * 1.3), math.ceil(box_height * 1.3)
            left = right = (box_width - width - 6) / 2
        align = "left" if icon else "center"
        set_label(wrapper, cell, card_markup(lines, align))
        actual_style(
            cell, whiteSpace="wrap", html="1", align=align, verticalAlign="middle", spacing="0",
            spacingLeft=f"{left:g}", spacingRight=f"{right:g}", spacingTop=f"{top:g}", spacingBottom="0",
        )
        boxes[cid] = (box_width, box_height)
        if icon:
            graph_root.append(icon_cell(cid, icon, ICON_X, (box_height + top - ICON_SIZE) / 2, ICON_SIZE))
    return boxes, edge_labels, cluster_titles


def box_distance(point: tuple[float, float], box: tuple[float, float, float, float]) -> float:
    x, y, width, height = box
    return math.hypot(max(x - point[0], 0, point[0] - x - width), max(y - point[1], 0, point[1] - y - height))


def midpoint(points: list[tuple[float, float]]) -> tuple[float, float]:
    """Where draw.io puts an edge's label before its offset: halfway along the polyline."""
    lengths = [math.dist(a, b) for a, b in zip(points, points[1:])]
    remaining = sum(lengths) / 2
    for (a, b), length in zip(zip(points, points[1:]), lengths):
        if length and remaining <= length:
            ratio = remaining / length
            return a[0] + (b[0] - a[0]) * ratio, a[1] + (b[1] - a[1]) * ratio
        remaining -= length
    return points[-1]


SUBGRAPH_DIRECTION = re.compile(r"^\s*subgraph\s+([A-Za-z0-9_]+)[^\n]*\n\s*direction\s+(TB|TD|BT|LR|RL)\b", re.MULTILINE)


def inner_directions(source: str) -> dict[str, str]:
    """The subgraphs that set their own `direction`, by Mermaid id."""
    return {name: "TB" if way == "TD" else way for name, way in SUBGRAPH_DIRECTION.findall(source)}


def dot_layout(path: Path, icons: dict[str, str], prefer: str, inner: dict[str, str] | None = None) -> None:
    """Lay a flowchart or state diagram out with Graphviz, then write positions and routes back.

    Graphviz has one direction per graph. A top-level subgraph that sets its own `direction` is laid
    out alone in that direction, then placed in the page as one fixed-size block, so a column of
    left-to-right lanes stays a column instead of a staircase.
    """
    tree = ET.parse(path)
    root = tree.getroot()
    graph_root = root.find(".//root")
    assert graph_root is not None
    boxes, edge_labels, cluster_titles = size_cells(root, icons)
    cells = {wrapper.get("id", ""): (wrapper, cell) for wrapper, cell in each_cell(root) if wrapper.get("id")}
    children: dict[str, list[str]] = {}
    for cid, (_, cell) in cells.items():
        children.setdefault(cell.get("parent", ""), []).append(cid)
    by_mermaid = {wrapper.get("mermaidId", "")[2:]: cid for cid, (wrapper, _) in cells.items() if wrapper.get("mermaidId", "").startswith("n:")}
    own_way = {
        by_mermaid[name]: way for name, way in (inner or {}).items()
        if name in by_mermaid and by_mermaid[name] in cluster_titles and cells[by_mermaid[name]][1].get("parent") == "1"
    }
    edges = [cid for cid, (_, cell) in cells.items() if cell.get("edge") == "1"]

    def descendants(cid: str) -> set[str]:
        found = {cid}
        for child in children.get(cid, []):
            found |= descendants(child)
        return found

    def anchor(cid: str) -> str | None:
        if cid in boxes:
            return cid
        if cid not in cluster_titles:
            return None
        for child in children.get(cid, []):
            found = anchor(child)
            if found:
                return found
        return f"{cid}-empty"

    def emit_item(cid: str, out: list[str], blocks: dict[str, tuple[float, float]]) -> None:
        if cid in blocks:
            width, height = blocks[cid]
            out.append(f'"{cid}" [width={width / 72:.4f}, height={height / 72:.4f}];')
        elif cid in cluster_titles:
            out.append(f'subgraph "cluster_{cid}" {{ label={fixed_label(cluster_titles[cid], 30)}; margin=16;')
            if anchor(cid) == f"{cid}-empty":
                out.append(f'"{cid}-empty" [width=0.3, height=0.3];')
            for child in children.get(cid, []):
                emit_item(child, out, blocks)
            out.append("}")
        elif cid in boxes:
            width, height = boxes[cid]
            out.append(f'"{cid}" [width={width / 72:.4f}, height={height / 72:.4f}];')

    def edge_line(cid: str, tail: str, head: str, ltail: str | None, lhead: str | None) -> str:
        attributes = [f'id="{cid}"']
        if ltail:
            attributes.append(f'ltail="cluster_{ltail}"')
        if lhead:
            attributes.append(f'lhead="cluster_{lhead}"')
        if cid in edge_labels:
            attributes.append(f"label={fixed_label(*edge_labels[cid])}")
        return f'"{tail}" -> "{head}" [{", ".join(attributes)}];'

    def run(rankdir: str, body: list[str]) -> dict:
        out = [
            "digraph G {",
            f"graph [rankdir={rankdir}, splines=polyline, compound=true, nodesep=0.5, ranksep=0.6, newrank=true];",
            'node [shape=box, fixedsize=true, label=""];',
            "edge [dir=none];",
            *body,
            "}",
        ]
        result = subprocess.run(["dot", "-Tjson"], input="\n".join(out), capture_output=True, text=True, check=True)
        return json.loads(result.stdout)

    def plain(cid: str, inside: set[str]) -> tuple[str, str | None] | None:
        """An edge end as Graphviz names it, with the cluster it clips to."""
        if cid not in inside:
            return None
        head = anchor(cid)
        return (head, cid if cid in cluster_titles else None) if head else None

    alone: dict[str, dict] = {}

    def block(cid: str) -> dict:
        """The subgraph laid out alone, in its own direction."""
        if cid not in alone:
            inside = descendants(cid)
            body: list[str] = []
            emit_item(cid, body, {})
            linked: set[str] = set()
            for eid in edges:
                _, cell = cells[eid]
                tail, head = plain(cell.get("source", ""), inside - {cid}), plain(cell.get("target", ""), inside - {cid})
                if tail and head:
                    body.append(edge_line(eid, tail[0], head[0], tail[1], head[1]))
                    linked |= {cell.get("source", ""), cell.get("target", "")}
            # A lane's unlinked cards keep their source order along the lane, as Mermaid shows them.
            row = [child for child in children.get(cid, []) if child in boxes]
            for left, right in zip(row, row[1:]):
                if left not in linked or right not in linked:
                    body.append(f'"{left}" -> "{right}" [style=invis];')
            alone[cid] = run(own_way[cid], body)
        return alone[cid]

    def flatten(layout: dict) -> tuple[dict[str, tuple[float, float, float, float]], list[tuple[str, list[tuple[float, float]], tuple[float, float] | None]]]:
        top = float(layout["bb"].split(",")[3])

        def point(text: str) -> tuple[float, float]:
            x, y = (float(value) for value in text.split(",")[-2:])
            return x, top - y

        placed: dict[str, tuple[float, float, float, float]] = {}
        for item in layout.get("objects", []):
            name = item.get("name", "")
            if name.startswith("cluster_") and "bb" in item:
                left, bottom, right, upper = (float(value) for value in item["bb"].split(","))
                placed[name[len("cluster_"):]] = (left, top - upper, right - left, upper - bottom)
            elif "pos" in item and name in cells:
                x, y = point(item["pos"])
                width, height = float(item["width"]) * 72, float(item["height"]) * 72
                placed[name] = (x - width / 2, y - height / 2, width, height)
        routes = []
        for edge in layout.get("edges", []):
            if edge.get("id") in cells and "pos" in edge:
                points = [point(token) for token in edge["pos"].split() if not token.startswith(("e,", "s,"))]
                routes.append((edge["id"], points, point(edge["lp"]) if "lp" in edge else None))
        return placed, routes

    def page(rankdir: str) -> dict:
        blocks: dict[str, tuple[float, float]] = {}
        for cid, way in own_way.items():
            if way != rankdir:
                placed, _ = flatten(block(cid))
                blocks[cid] = placed[cid][2:]
        owner = {member: cid for cid in blocks for member in descendants(cid)}
        body: list[str] = []
        for cid in children.get("1", []):
            emit_item(cid, body, blocks)
        everything = set(cells)
        for eid in edges:
            _, cell = cells[eid]
            source, target = cell.get("source", ""), cell.get("target", "")
            if source in owner and owner[source] == owner.get(target):
                continue
            tail = (owner[source], None) if source in owner else plain(source, everything)
            head = (owner[target], None) if target in owner else plain(target, everything)
            if tail and head:
                body.append(edge_line(eid, tail[0], head[0], tail[1], head[1]))
        layout = run(rankdir, body)
        layout["blocks"] = blocks
        return layout

    layout = page(prefer)
    if prefer == "LR" and float(layout["bb"].split(",")[2]) > MAX_WIDTH:
        upright = page("TB")
        if float(upright["bb"].split(",")[2]) < float(layout["bb"].split(",")[2]):
            layout = upright
    absolute, routes = flatten(layout)
    for cid in layout["blocks"]:
        placed, inner_routes = flatten(block(cid))
        bx, by = absolute[cid][:2]
        ox, oy = placed[cid][:2]
        for name, (x, y, width, height) in placed.items():
            absolute[name] = (bx + x - ox, by + y - oy, width, height)
        for eid, points, label in inner_routes:
            moved = [(x + bx - ox, y + by - oy) for x, y in points]
            routes.append((eid, moved, (label[0] + bx - ox, label[1] + by - oy) if label else None))

    for cid, (x, y, width, height) in absolute.items():
        _, cell = cells[cid]
        geometry = cell.find("mxGeometry")
        if geometry is None:
            continue
        ox, oy = absolute[cell.get("parent", "1")][:2] if cell.get("parent", "1") in absolute else (0.0, 0.0)
        for key, value in {"x": x - ox, "y": y - oy, "width": width, "height": height}.items():
            geometry.set(key, f"{value:.1f}")

    def constraint(end: tuple[float, float], box: tuple[float, float, float, float]) -> tuple[str, str]:
        x, y, width, height = box
        return f"{min(1, max(0, (end[0] - x) / width)):.4f}", f"{min(1, max(0, (end[1] - y) / height)):.4f}"

    routed = []
    for cid, corners, label in routes:
        wrapper, cell = cells[cid]
        source, target = cell.get("source", ""), cell.get("target", "")
        if source not in absolute or target not in absolute:
            continue
        # Every control point, not every third: a bend Graphviz draws as one curve keeps its detour.
        # Graphviz may list a reversed (upward) edge's points from its head.
        if box_distance(corners[0], absolute[source]) > box_distance(corners[0], absolute[target]):
            corners.reverse()
        exit_x, exit_y = constraint(corners[0], absolute[source])
        entry_x, entry_y = constraint(corners[-1], absolute[target])
        drop_style(cell, "curved", "edgeStyle")
        actual_style(
            cell, edgeStyle="none", rounded="1", arcSize="16", exitX=exit_x, exitY=exit_y, exitPerimeter="1",
            entryX=entry_x, entryY=entry_y, entryPerimeter="1",
        )
        cell.set("parent", "1")
        geometry = cell.find("mxGeometry")
        assert geometry is not None
        for child in list(geometry):
            geometry.remove(child)
        geometry.attrib = {"relative": "1", "as": "geometry"}
        if len(corners) > 2:
            array = ET.SubElement(geometry, "Array", {"as": "points"})
            for x, y in corners[1:-1]:
                ET.SubElement(array, "mxPoint", {"x": f"{x:.1f}", "y": f"{y:.1f}"})
        if label:
            mx, my = midpoint(corners)
            ET.SubElement(geometry, "mxPoint", {"x": f"{label[0] - mx:.1f}", "y": f"{label[1] - my:.1f}", "as": "offset"})
        routed.append(wrapper)
    # Edges go last, so they draw above the clusters they cross.
    for wrapper in routed:
        graph_root.remove(wrapper)
        graph_root.append(wrapper)
    tree.write(path, encoding="utf-8", xml_declaration=True)


def place_custom_icons(path: Path, icons: dict[str, str]) -> None:
    """The two hand-placed diagrams get their icon cells here; their polish sets the geometry."""
    tree = ET.parse(path)
    graph_root = tree.getroot().find(".//root")
    assert graph_root is not None
    for wrapper, cell in list(each_cell(tree.getroot())):
        if cell.get("vertex") == "1" and wrapper.get("mermaidId", "").startswith("n:") and not is_container(cell):
            icon = choose_icon(label_of(wrapper, cell), icons)
            if icon:
                graph_root.append(icon_cell(wrapper.get("id", ""), icon, 10, 10, 20))
    tree.write(path, encoding="utf-8", xml_declaration=True)


# ── The two hand-placed diagrams ──────────────────────────────────────────────


def landing_edge(cell: ET.Element, source: tuple[float, float], target: tuple[float, float], points: list[tuple[float, float]], exit_x: float, entry_x: float) -> None:
    vertical = not points and source[0] == target[0]
    upward = vertical and source[1] > target[1]
    actual_style(
        cell, edgeStyle="orthogonalEdgeStyle", exitX=str(exit_x), exitY=("0" if upward else "1") if vertical else "0.5",
        entryX=str(entry_x), entryY=("1" if upward else "0") if vertical else "0.5",
    )
    geometry = cell.find("mxGeometry")
    assert geometry is not None
    for child in list(geometry):
        geometry.remove(child)
    geometry.set("relative", "1")
    ET.SubElement(geometry, "mxPoint", {"x": str(source[0]), "y": str(source[1]), "as": "sourcePoint"})
    ET.SubElement(geometry, "mxPoint", {"x": str(target[0]), "y": str(target[1]), "as": "targetPoint"})
    array = ET.SubElement(geometry, "Array", {"as": "points"})
    for x, y in points:
        ET.SubElement(array, "mxPoint", {"x": str(x), "y": str(y)})


def polish(
    path: Path,
    positions: dict[str, tuple[float, float, float, float]],
    labels: dict[str, tuple[str, str, str]],
    sandbox: tuple[str, dict[str, str]],
    cards: dict[str, tuple[str, str]],
    icon_x: float,
    routes: dict,
    edge_styles: dict[str, dict[str, str]],
    keep_labels: set[str],
    drop_edge: str,
) -> None:
    """Place a hand-laid diagram: card positions, labels, icons and edge routes, all fixed here."""
    tree = ET.parse(path)
    root = tree.getroot()
    cells: dict[str, ET.Element] = {}
    graph_root = root.find(".//root")
    assert graph_root is not None
    for wrapper, cell in list(each_cell(root)):
        mid = wrapper.get("mermaidId", "")
        cells[mid] = cell
        if mid.startswith("e:") and mid not in keep_labels:
            wrapper.set("label", "")
        if mid == drop_edge:
            if wrapper in list(graph_root):
                graph_root.remove(wrapper)
            continue
        if mid not in positions:
            continue
        geometry = cell.find("mxGeometry")
        if geometry is None:
            continue
        x, y, width, height = positions[mid]
        for key, value in {"x": x, "y": y, "width": width, "height": height}.items():
            geometry.set(key, str(value))
        if mid == "n:sandbox":
            wrapper.set("label", sandbox[0])
            actual_style(cell, **sandbox[1])
            continue
        title, body, body_size = labels[mid]
        formatted = (
            f'<div data-ogenki-title="true" style="font-family:Space Grotesk;font-weight:700;font-size:14px;line-height:1.25;text-align:center">{title}</div>'
            f'<div style="font-family:Inter;font-weight:400;font-size:{body_size};line-height:1.4;text-align:center">{body}</div>'
        )
        wrapper.set("label", formatted)
        wrapper.set("mermaidBaseValue", formatted)
        fill, stroke = cards.get(mid, ("#f5f6fc", "#b9bfdc"))
        actual_style(
            cell, fillColor=fill, strokeColor=stroke, fontColor="#12163a", rounded="1", arcSize="12",
            align="center", verticalAlign="middle", spacing="2", spacingLeft=f"{icon_x + 24:g}", spacingRight="8",
            strokeWidth="1.25",
        )
        for candidate in root.iter("mxCell"):
            if candidate.get("id") == f"ogenki-icon-{wrapper.get('id')}":
                icon_geometry = candidate.find("mxGeometry")
                if icon_geometry is not None:
                    icon_geometry.attrib.update({"x": f"{icon_x:g}", "y": f"{(height - 20) / 2:g}", "width": "20", "height": "20"})
    for mid, (source, target, points, exit_x, entry_x) in routes.items():
        if mid in cells:
            landing_edge(cells[mid], source, target, points, exit_x, entry_x)
    for mid, updates in edge_styles.items():
        actual_style(cells[mid], **updates)
    tree.write(path, encoding="utf-8", xml_declaration=True)


def polish_landing(path: Path) -> None:
    polish(
        path,
        positions={
            "n:intake": (12, 54, 190, 84),
            "n:factory": (234, 54, 190, 84),
            "n:sandbox": (456, 16, 316, 150),
            "n:harness": (16, 37, 284, 46),
            "n:bridge": (16, 93, 284, 44),
            "n:gateway": (360, 198, 300, 48),
            "n:broker": (690, 198, 340, 48),
            "n:gate": (812, 42, 400, 108),
        },
        labels={
            "n:intake": ("Intake", "MCP · Slack · GitHub<br>factory/ready", "12.5px"),
            "n:factory": ("maku-factory", "triage · role tokens<br>kill switch · budgets", "12.5px"),
            "n:harness": ("Agent harness", "default-deny egress · agent/** branch", "12px"),
            "n:bridge": ("maku-bridge sidecar", "redacted event stream · steering", "12.5px"),
            "n:gateway": ("agentgateway", "per-run JWT · data classes · USD caps", "12.5px"),
            "n:broker": ("maku-broker · PostgreSQL RLS", "immutable room log · watch · steer · approve", "12.5px"),
            "n:gate": (
                "MergePolicy gate &amp; Merger App",
                "shadow by default · diff shape · reviewer verdict<br>required CI · daily cap · post-merge revert breaker<br>human approval for every other PR",
                "12.5px",
            ),
        },
        sandbox=("AGENT SUBSTRATE (GVISOR / MICROVM)", {
            "fillColor": "#f2effc", "strokeColor": "#6a4bd8", "dashed": "1", "dashPattern": "6 4", "fixDash": "1",
            "fontFamily": "JetBrains Mono", "fontSize": "11", "fontStyle": "1", "fontColor": "#6a4bd8",
            "align": "center", "verticalAlign": "top", "spacingTop": "7", "rounded": "1", "arcSize": "14",
        }),
        cards={"n:gateway": ("#e7f0f9", "#1d63b0"), "n:gate": ("#eaf6f1", "#11795a")},
        icon_x=10,
        routes={
            "e:intake->factory#0": ((202, 96), (234, 96), [], 1, 0),
            "e:factory->sandbox#0": ((424, 76), (456, 76), [], 1, 0),
            "e:harness->gateway#0": ((486, 99), (510, 198), [(486, 104), (436, 104), (436, 180), (510, 180)], 0.0493, 0.5),
            "e:bridge->broker#0": ((740, 153), (740, 198), [], 0.9437, 0.1471),
            "e:harness->gate#0": ((756, 76), (812, 96), [(784, 76), (784, 96)], 1, 0),
        },
        edge_styles={"e:factory->sandbox#0": {"exitY": "0.26", "entryY": "0.4"}, "e:harness->gateway#0": {"exitY": "1", "entryY": "0"}},
        keep_labels=set(),
        drop_edge="e:harness->bridge#0",
    )


def polish_overview(path: Path) -> None:
    small = {"fontSize": "11", "labelWidth": "120"}
    polish(
        path,
        positions={
            "n:human": (14, 104, 190, 70),
            "n:gh": (14, 279, 190, 80),
            "n:factory": (254, 279, 190, 80),
            "n:room": (514, 94, 220, 90),
            "n:sandbox": (514, 244, 220, 150),
            "n:bridge": (15, 36, 190, 44),
            "n:agent": (15, 94, 190, 50),
            "n:gateway": (834, 303, 200, 120),
            "n:models": (1094, 313, 220, 100),
            "n:obs": (580, 484, 220, 56),
        },
        labels={
            "n:human": ("Maintainer", "labels · steers · reviews", "12px"),
            "n:gh": ("GitHub", "issue · pull request", "12px"),
            "n:factory": ("maku-factory", "issue → task · git token", "12px"),
            "n:room": ("Room · maku-broker", "shared log · watch · steer", "12px"),
            "n:agent": ("Coding agent", "OpenCode · OpenHands", "12px"),
            "n:bridge": ("maku-bridge", "redacted events · steering", "12px"),
            "n:gateway": ("agentgateway", "per-run identity · budgets", "12px"),
            "n:models": ("Models", "Claude · GLM · Kimi<br>Mistral · Gemini", "12px"),
            "n:obs": ("Observability", "Victoria stack · Grafana", "12px"),
        },
        sandbox=("Agent Substrate (gVisor / microVM)", {
            "fillColor": "#f2effc", "strokeColor": "#6a4bd8", "dashed": "1", "dashPattern": "6 4", "fixDash": "1",
            "fontFamily": "Space Grotesk", "fontSize": "11.5", "fontStyle": "1", "fontColor": "#6a4bd8",
            "align": "left", "verticalAlign": "top", "spacingTop": "7", "spacingLeft": "10", "rounded": "1", "arcSize": "14",
        }),
        cards={"n:gateway": ("#e7f0f9", "#1d63b0")},
        icon_x=8,
        routes={
            "e:human->gh#0": ((109, 174), (109, 279), [], 0.5, 0.5),
            "e:gh->factory#0": ((204, 319), (254, 319), [], 1, 0),
            "e:factory->sandbox#0": ((444, 319), (514, 363), [(489, 319), (489, 363)], 1, 0),
            "e:factory->room#0": ((349, 279), (514, 164), [(349, 214), (474, 214), (474, 164)], 0.5, 0),
            "e:human->room#0": ((204, 139), (514, 139), [], 1, 0),
            "e:bridge->room#0": ((710, 280), (710, 184), [], 0.953, 0.891),
            "e:agent->gateway#0": ((719, 363), (834, 363), [], 1, 0),
            "e:gateway->models#0": ((1034, 363), (1094, 363), [], 1, 0),
            "e:agent->gh#0": ((569, 388), (109, 359), [(569, 444), (109, 444)], 0.211, 0.5),
            "e:agent->obs#0": ((624, 388), (624, 484), [], 0.5, 0.2),
        },
        edge_styles={
            "e:human->gh#0": small, "e:human->room#0": small, "e:bridge->room#0": small,
            "e:gateway->models#0": small, "e:agent->obs#0": small,
            "e:factory->room#0": {**small, "exitY": "0", "entryY": "0.778"},
            "e:factory->sandbox#0": {**small, "exitY": "0.5", "entryY": "0.793", "labelWidth": "70"},
            "e:agent->gh#0": {**small, "exitY": "1", "entryY": "1", "labelWidth": "200"},
            "e:gh->factory#0": {**small, "labelWidth": "70"},
            "e:agent->gateway#0": {**small, "labelWidth": "70"},
        },
        keep_labels={
            "e:human->room#0", "e:factory->sandbox#0", "e:factory->room#0", "e:agent->gateway#0",
            "e:agent->gh#0", "e:agent->obs#0",
        },
        drop_edge="e:agent->bridge#0",
    )


# ── SVG export ────────────────────────────────────────────────────────────────

FALLBACK = re.compile(
    r'<switch>(<foreignObject\b[^>]*?) requiredFeatures="[^"]*"([^>]*>.*?</foreignObject>)(?:<image\b[^>]*/>|<text\b[^>]*>.*?</text>)?</switch>',
    re.DOTALL,
)


def finish_svg(path: Path) -> None:
    """Drop draw.io's rasterised copy of every label and embed only the glyphs the diagram shows.

    Browsers render the HTML labels themselves, so each <switch>'s PNG fallback is dead weight, and
    an SVG shown through <img> cannot load the site's fonts, so each export carries its own subset.
    """
    from fontTools import subset

    data = FALLBACK.sub(r"\1\2", path.read_text())
    data = re.sub(r'<defs><style data-ogenki-fonts="true">.*?</style></defs>', "", data, flags=re.DOTALL)
    shown = re.findall(r"<foreignObject\b.*?</foreignObject>|<text\b.*?</text>", data, re.DOTALL)
    text = "".join(html.unescape(re.sub(r"<[^>]+>", " ", part)) for part in shown) + " "
    declarations = []
    for family, filename in FONTS.items():
        if family not in data:
            continue
        options = subset.Options()
        options.flavor = "woff2"
        options.layout_features = ["*"]
        font = subset.load_font(str(FONT_DIR / filename), options)
        subsetter = subset.Subsetter(options)
        subsetter.populate(text=text)
        subsetter.subset(font)
        buffer = io.BytesIO()
        subset.save_font(font, buffer, options)
        declarations.append(
            f"@font-face{{font-family:'{family}';font-style:normal;font-weight:100 900;"
            f"src:url(data:font/woff2;base64,{base64.b64encode(buffer.getvalue()).decode()}) format('woff2');}}"
        )
    opening = re.search(r"<svg\b[^>]*>", data)
    if not opening:
        raise ValueError(f"Cannot add Ogenki fonts to {path}")
    style = f'<defs><style data-ogenki-fonts="true">{"".join(declarations)}</style></defs>'
    path.write_text(data[: opening.end()] + style + data[opening.end():])


def export_all(binary: str, destination: Path, only: set[str] | None = None) -> None:
    icons = load_icons()
    sources = sorted(source for source in OUTPUT.glob("*.drawio") if not only or source.stem in only)
    for source in sources:
        if source.stem == "landing-trust-boundary":
            polish_landing(source)
        elif source.stem == "agent-factory-overview":
            polish_overview(source)
        refresh_icons(source, icons)
    destination.mkdir(parents=True, exist_ok=True)

    def export(source: Path) -> None:
        run_drawio([
            "-x", "-f", "svg", "--svg-theme", "light", "--embed-svg-images", "--border", "24",
            "-o", str(destination / f"{source.stem}.svg"), str(source),
        ], binary, quiet=True, timeout=180)

    def export_in_parallel(source: Path) -> Path | None:
        try:
            export(source)
        except subprocess.CalledProcessError:
            return source
        return None

    with ThreadPoolExecutor(max_workers=4) as executor:
        failed = [source for source in executor.map(export_in_parallel, sources) if source]
    for source in failed:
        export(source)
    for source in destination.glob("*.svg"):
        finish_svg(source)
        shutil.copyfile(source, OUTPUT / source.name)


# ── Pages ─────────────────────────────────────────────────────────────────────


def slugify(value: str) -> str:
    value = re.sub(r"[`*_{}\[\]()]", "", value.lower())
    value = re.sub(r"[^a-z0-9]+", "-", value).strip("-")
    return value[:72].strip("-")


# draw.io's Mermaid import misreads `'`, `[` and `]` inside a quoted label (`log[("the room's log")]`,
# `"routines[]"`): it splits the node. They cross the import as private-use characters instead.
SHIELDED = {"'": "\ue000", "[": "\ue001", "]": "\ue002"}


def shield(source: str) -> str:
    def inside(match: re.Match[str]) -> str:
        text = match.group(0)
        for plain_char, stand_in in SHIELDED.items():
            text = text.replace(plain_char, stand_in)
        return text

    return re.sub(r'"[^"\n]*"', inside, source)


def unshield(text: str) -> str:
    for plain_char, stand_in in SHIELDED.items():
        text = text.replace(stand_in, "&#39;" if plain_char == "'" else plain_char)
    return text


HEADING = re.compile(r"^#{2,6}\s+(.+?)(?:\s+\{[^}]+\})?$", re.MULTILINE)
IMAGE = re.compile(r"!\[(?:\\.|[^\]\\])*\]\(/images/diagrams/([a-z0-9-]+)\.svg\)")


def heading_before(text: str, position: int, relative: Path) -> str:
    """A diagram's title: the last heading above it, else the page's name."""
    headings = HEADING.findall(text[:position])
    return headings[-1] if headings else relative.name.replace("-", " ").title()


def refresh_alt() -> None:
    """Rewrite every diagram's alt text from its .drawio, the diagrams' source of truth."""
    for page in sorted(CONTENT.rglob("*.md")):
        text = page.read_text()
        relative = page.relative_to(CONTENT).with_suffix("")

        def swap(match: re.Match[str]) -> str:
            source = OUTPUT / f"{match.group(1)}.drawio"
            if not source.exists():
                return match.group(0)
            alt = alt_text(source, heading_before(text, match.start(), relative))
            return f"![{alt}](/images/diagrams/{match.group(1)}.svg)"

        updated = IMAGE.sub(swap, text)
        if updated != text:
            page.write_text(updated)


def discover() -> tuple[list[Diagram], dict[Path, list[Diagram]]]:
    diagrams: list[Diagram] = []
    pages: dict[Path, list[Diagram]] = {}
    used: set[str] = set()
    for page in sorted(CONTENT.rglob("*.md")):
        text = page.read_text()
        matches = list(MERMAID.finditer(text))
        if not matches:
            continue
        relative = page.relative_to(CONTENT).with_suffix("")
        page_slug = slugify(str(relative).replace("/index", "").replace("_index", "section"))
        pages[page] = []
        for match in matches:
            source = match.group(1)
            title = heading_before(text, match.start(), relative)
            base = f"{page_slug}-{slugify(title)}"
            slug = base
            suffix = 2
            while slug in used:
                slug = f"{base}-{suffix}"
                suffix += 1
            used.add(slug)
            body = "\n".join(line for line in source.splitlines() if not line.lstrip().startswith("%%")).lstrip()
            kind = next((name for prefix, name in [("sequenceDiagram", "sequence"), ("stateDiagram", "state"), ("erDiagram", "er")] if body.startswith(prefix)), "flow")
            diagram = Diagram(slug, title, source, page, match, kind)
            diagrams.append(diagram)
            pages[page].append(diagram)
    diagrams.extend(EXTRA)
    return diagrams, pages


def direction(source: str) -> str:
    found = re.search(r"^\s*(?:flowchart|graph)\s+(LR|RL|TB|TD|BT)\b", source, re.MULTILINE)
    return "LR" if found and found.group(1) in {"LR", "RL"} else "TB"


def clean_text(value: str) -> str:
    """A label as one line of plain text: tags out first, so an escaped `<name>` survives."""
    value = re.sub(r"<br\s*/?>|</div>", ", ", value).replace("\n", ", ")
    value = html.unescape(re.sub(r"<[^>]+>", " ", value))
    value = re.sub(r"\s+", " ", value).strip()
    # A line that ends in a comma or colon, then the comma that joins lines: `token,, seq`.
    value = re.sub(r"\s*,(\s*,)+", ",", value)
    return re.sub(r":\s*,", ":", value).strip(" ,")


def alt_text(path: Path, title: str, limit: int = 400) -> str:
    """The diagram's title, then its boxes and labelled links, cut after a whole item, never mid-word."""
    tree = ET.parse(path)
    labels: dict[str, str] = {}
    edges: list[tuple[str, str, str]] = []
    for wrapper, cell in each_cell(tree.getroot()):
        label = clean_text(label_of(wrapper, cell))
        if cell.get("vertex") == "1" and wrapper.get("mermaidId", "").startswith("n:") and label and not is_container(cell):
            labels[wrapper.get("id", "")] = label
        elif cell.get("edge") == "1" and label:
            edges.append((cell.get("source", ""), cell.get("target", ""), label))
    items = list(dict.fromkeys(labels.values()))
    items += [f"{labels[source]} to {labels[target]}: {label}" for source, target, label in edges if source in labels and target in labels]
    text = title.rstrip(".") + "."
    for index, item in enumerate(items):
        separator = " " if index == 0 else "; "
        tail = f"; and {len(items) - index - 1} more" if index < len(items) - 1 else ""
        if index and len(text) + len(separator) + len(item) + len(tail) > limit:
            text += f"; and {len(items) - index} more"
            break
        text += separator + item
    # The site's image hook reads `.PlainText`, which keeps a backslash and strips `<name>` as a tag:
    # brackets go in as entities, a placeholder in angle brackets as `‹name›`.
    text = re.sub(r"\s+", " ", text).strip()
    return text.translate({ord("["): "&#91;", ord("]"): "&#93;", ord("<"): "‹", ord(">"): "›"})


def update_pages(pages: dict[Path, list[Diagram]]) -> None:
    for page, diagrams in pages.items():
        text = page.read_text()
        for diagram in reversed(diagrams):
            assert diagram.match is not None
            alt = alt_text(OUTPUT / f"{diagram.slug}.drawio", diagram.title)
            text = text[: diagram.match.start()] + f"![{alt}](/images/diagrams/{diagram.slug}.svg)" + text[diagram.match.end():]
        page.write_text(text)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--drawio", default=os.environ.get("DRAWIO", "drawio"))
    parser.add_argument("--export-only", action="store_true")
    parser.add_argument("--update-pages", action="store_true")
    parser.add_argument("--only", default="", help="comma-separated slugs to build or export alone")
    args = parser.parse_args()
    only = {slug for slug in args.only.split(",") if slug} or None
    if args.export_only:
        with tempfile.TemporaryDirectory(prefix=".diagram-export-", dir=ROOT / "website") as temporary:
            export_all(args.drawio, Path(temporary), only)
        refresh_alt()
        print("Exported the draw.io sources to SVG and refreshed their alt text")
        return
    diagrams, pages = discover()
    if not pages:
        raise SystemExit("No Mermaid blocks remain; use --export-only to rebuild the SVGs")
    diagrams = [diagram for diagram in diagrams if not only or diagram.slug in only]
    OUTPUT.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".diagram-build-", dir=ROOT / "website") as temporary:
        work = Path(temporary)
        mmd, raw = work / "mmd", work / "raw"
        mmd.mkdir()
        raw.mkdir()
        for diagram in diagrams:
            (mmd / f"{diagram.slug}.mmd").write_text(shield(diagram.source) + "\n")
        run_drawio(["-x", "-f", "xml", "-o", str(raw), str(mmd)], args.drawio)
        for source in raw.glob("*.xml"):
            source.write_text(unshield(source.read_text()))
        icons = load_icons()
        for diagram in diagrams:
            source = raw / f"{diagram.slug}.xml"
            prepare_styles(source, diagram.kind)
            if diagram.kind in {"flow", "state"}:
                dot_layout(source, icons, direction(diagram.source), inner_directions(diagram.source))
            elif diagram.kind == "custom":
                place_custom_icons(source, icons)
            shutil.copyfile(source, OUTPUT / f"{diagram.slug}.drawio")
        export_all(args.drawio, work / "svg", {diagram.slug for diagram in diagrams})
    if args.update_pages:
        update_pages({page: [d for d in items if d in diagrams] for page, items in pages.items()})
    print(f"Built {len(diagrams)} Ogenki draw.io diagrams and SVG exports")


if __name__ == "__main__":
    main()
