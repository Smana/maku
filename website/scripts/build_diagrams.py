#!/usr/bin/env python3
"""Build editable Ogenki draw.io diagrams and their SVG exports from website Mermaid blocks."""

from __future__ import annotations

import argparse
import base64
import html
import os
import re
import shutil
import subprocess
import tempfile
import xml.etree.ElementTree as ET
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CONTENT = ROOT / "website/content"
OUTPUT = ROOT / "website/static/images/diagrams"
MERMAID = re.compile(r"```mermaid\n(.*?)\n```", re.DOTALL)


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
  subgraph sandbox["Agent run · gVisor sandbox"]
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
    ),
    Diagram(
        "landing-trust-boundary",
        "Composable stack: controls outside the sandbox",
        '''flowchart LR
  intake["Intake<br/>MCP · Slack · GitHub<br/>factory/ready"] --> factory["maku-factory<br/>triage · role tokens<br/>kill switch · budgets"]
  factory -->|"scoped per-run token"| sandbox
  subgraph sandbox["Untrusted · gVisor sandbox"]
    harness["Agent harness<br/>default-deny egress · agent/** branch"]
    bridge["maku-bridge sidecar<br/>redacted event stream · steering"]
    harness --> bridge
  end
  harness -->|"every model request"| gateway["agentgateway<br/>per-run JWT · data classes · USD caps"]
  bridge -->|"immutable events"| broker["maku-broker · PostgreSQL RLS<br/>room log · watch · steer · approve"]
  harness -->|"pull request"| gate["MergePolicy gate · Merger App<br/>shadow replay · reviewer verdict · required CI<br/>daily cap · post-merge revert breaker"]
''',
    ),
]


def run_drawio(args: list[str], binary: str, quiet: bool = False) -> None:
    command = [binary, "--no-sandbox", *args]
    if not os.environ.get("DISPLAY") and not os.environ.get("WAYLAND_DISPLAY"):
        xvfb = shutil.which("xvfb-run")
        if xvfb and binary.endswith("/drawio"):
            command = [xvfb, "-a", *command]
    env = os.environ.copy()
    env.setdefault("ELECTRON_DISABLE_GPU", "1")
    result = subprocess.run(command, cwd=ROOT, env=env, capture_output=quiet, text=quiet)
    if result.returncode:
        if quiet:
            print(result.stdout, end="")
            print(result.stderr, end="")
        raise subprocess.CalledProcessError(result.returncode, command)


def format_card_labels(path: Path) -> None:
    tree = ET.parse(path)
    for wrapper, cell in each_cell(tree.getroot()):
        if cell.get("vertex") != "1":
            continue
        mid = wrapper.get("mermaidId", "")
        style = cell.get("style", "")
        if not mid.startswith("n:") or mid.startswith("n:note") or "verticalAlign=top" in style or "shape=umlLifeline" in style:
            continue
        label = label_of(wrapper, cell)
        if not label or "data-ogenki-title" in label:
            continue
        lines = label.splitlines()
        title = html.escape(lines[0], quote=False)
        formatted = f'<div data-ogenki-title="true" style="font-family:Space Grotesk;font-weight:700;font-size:17px;line-height:1.25">{title}</div>'
        if len(lines) > 1:
            body = "<br>".join(html.escape(line, quote=False) for line in lines[1:])
            formatted += f'<div style="font-family:Inter;font-weight:400;font-size:15px;line-height:1.4">{body}</div>'
        wrapper.set("label", formatted)
        wrapper.set("mermaidBaseValue", formatted)
    tree.write(path, encoding="utf-8", xml_declaration=True)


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


def polish_landing(path: Path) -> None:
    tree = ET.parse(path)
    root = tree.getroot()
    positions = {
        "n:intake": (12, 54, 166, 84),
        "n:factory": (216, 54, 168, 84),
        "n:sandbox": (422, 16, 280, 150),
        "n:harness": (16, 37, 248, 46),
        "n:bridge": (16, 93, 248, 44),
        "n:gateway": (350, 198, 276, 48),
        "n:broker": (646, 198, 320, 48),
        "n:gate": (750, 42, 378, 108),
    }
    labels = {
        "n:intake": ("Intake", "MCP · Slack · GitHub<br>factory/ready"),
        "n:factory": ("maku-factory", "triage · role tokens<br>kill switch · budgets"),
        "n:harness": ("Agent harness", "default-deny egress · agent/** branch"),
        "n:bridge": ("maku-bridge sidecar", "redacted event stream · steering"),
        "n:gateway": ("agentgateway", "per-run JWT · data classes · USD caps"),
        "n:broker": ("maku-broker · PostgreSQL RLS", "immutable room log · watch · steer · approve"),
        "n:gate": ("MergePolicy gate & Merger App", "shadow by default · diff shape · reviewer verdict<br>required CI · daily cap · post-merge revert breaker<br>human approval for every other PR"),
    }
    cells: dict[str, ET.Element] = {}
    graph_root = root.find(".//root")
    assert graph_root is not None
    for wrapper, cell in list(each_cell(root)):
        mid = wrapper.get("mermaidId", "")
        cells[mid] = cell
        if mid.startswith("e:"):
            wrapper.set("label", "")
        if mid == "e:harness->bridge#0":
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
            wrapper.set("label", "UNTRUSTED · GVISOR SANDBOX")
            actual_style(
                cell, fillColor="#f2effc", strokeColor="#6a4bd8", dashed="1", dashPattern="6 4", fixDash="1",
                fontFamily="JetBrains Mono", fontSize="11.5", fontStyle="1", fontColor="#6a4bd8",
                align="center", verticalAlign="top", spacingTop="7", rounded="1", arcSize="14",
            )
            continue
        title, body = labels[mid]
        body_size = "12px" if mid == "n:harness" else "12.5px"
        formatted = (
            f'<div data-ogenki-title="true" style="font-family:Space Grotesk;font-weight:700;font-size:14px;line-height:1.25;text-align:center">{title}</div>'
            f'<div style="font-family:Inter;font-weight:400;font-size:{body_size};line-height:1.4;text-align:center">{body}</div>'
        )
        wrapper.set("label", formatted)
        wrapper.set("mermaidBaseValue", formatted)
        fill, stroke = "#f5f6fc", "#b9bfdc"
        if mid == "n:gateway":
            fill, stroke = "#e7f0f9", "#1d63b0"
        elif mid == "n:gate":
            fill, stroke = "#eaf6f1", "#11795a"
        actual_style(
            cell, fillColor=fill, strokeColor=stroke, fontColor="#12163a", rounded="1", arcSize="12",
            align="center", verticalAlign="middle", spacingLeft="12", spacingRight="4", strokeWidth="1.25",
        )
        icon_id = f"ogenki-icon-{wrapper.get('id')}"
        for candidate in root.iter("mxCell"):
            if candidate.get("id") == icon_id:
                icon_geometry = candidate.find("mxGeometry")
                if icon_geometry is not None:
                    icon_geometry.set("x", "10")
                    icon_geometry.set("y", str((height - 20) / 2))
                    icon_geometry.set("width", "20")
                    icon_geometry.set("height", "20")
    routes = {
        "e:intake->factory#0": ((178, 96), (216, 96), [], 1, 0),
        "e:factory->sandbox#0": ((384, 76), (422, 76), [], 1, 0),
        "e:harness->gateway#0": ((462, 99), (490, 198), [(462, 104), (410, 104), (410, 180), (490, 180)], 0.097, 0.507),
        "e:bridge->broker#0": ((670, 153), (670, 198), [], 0.935, 0.075),
        "e:harness->gate#0": ((686, 76), (750, 96), [(716, 76), (716, 96)], 1, 0),
    }
    for mid, (source, target, points, exit_x, entry_x) in routes.items():
        if mid in cells:
            cells[mid].set("label", "")
            landing_edge(cells[mid], source, target, points, exit_x, entry_x)
    actual_style(cells["e:factory->sandbox#0"], exitY="0.26", entryY="0.4")
    actual_style(cells["e:harness->gateway#0"], exitY="1", entryY="0")
    tree.write(path, encoding="utf-8", xml_declaration=True)


def polish_overview(path: Path) -> None:
    tree = ET.parse(path)
    root = tree.getroot()
    positions = {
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
    }
    labels = {
        "n:human": ("Maintainer", "labels · steers · reviews"),
        "n:gh": ("GitHub", "issue · pull request"),
        "n:factory": ("maku-factory", "issue → task · git token"),
        "n:room": ("Room · maku-broker", "shared log · watch · steer"),
        "n:agent": ("Coding agent", "OpenCode · OpenHands"),
        "n:bridge": ("maku-bridge", "redacted events · steering"),
        "n:gateway": ("agentgateway", "per-run identity · budgets"),
        "n:models": ("Models", "Claude · GLM · Kimi<br>Mistral · Gemini"),
        "n:obs": ("Observability", "Victoria stack · Grafana"),
    }
    cells: dict[str, ET.Element] = {}
    graph_root = root.find(".//root")
    assert graph_root is not None
    for wrapper, cell in list(each_cell(root)):
        mid = wrapper.get("mermaidId", "")
        cells[mid] = cell
        if mid in {"e:gh->factory#0", "e:bridge->room#0"}:
            wrapper.set("label", "")
        if mid == "e:agent->bridge#0":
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
            wrapper.set("label", "Agent run · gVisor sandbox")
            actual_style(
                cell, fillColor="#f2effc", strokeColor="#6a4bd8", dashed="1", dashPattern="6 4", fixDash="1",
                fontFamily="Space Grotesk", fontSize="13", fontStyle="1", fontColor="#6a4bd8",
                align="left", verticalAlign="top", spacingTop="6", spacingLeft="12", rounded="1", arcSize="14",
            )
            continue
        title, body = labels[mid]
        formatted = (
            f'<div data-ogenki-title="true" style="font-family:Space Grotesk;font-weight:700;font-size:14px;line-height:1.25;text-align:center">{title}</div>'
            f'<div style="font-family:Inter;font-weight:400;font-size:12px;line-height:1.4;text-align:center">{body}</div>'
        )
        wrapper.set("label", formatted)
        wrapper.set("mermaidBaseValue", formatted)
        fill, stroke = ("#e7f0f9", "#1d63b0") if mid == "n:gateway" else ("#f5f6fc", "#b9bfdc")
        actual_style(
            cell, fillColor=fill, strokeColor=stroke, fontColor="#12163a", rounded="1", arcSize="12",
            align="center", verticalAlign="middle", spacingLeft="24", spacingRight="4", strokeWidth="1.25",
        )
        icon_id = f"ogenki-icon-{wrapper.get('id')}"
        for candidate in root.iter("mxCell"):
            if candidate.get("id") == icon_id:
                icon_geometry = candidate.find("mxGeometry")
                if icon_geometry is not None:
                    icon_geometry.set("x", "8")
                    icon_geometry.set("y", str((height - 20) / 2))
                    icon_geometry.set("width", "20")
                    icon_geometry.set("height", "20")
    routes = {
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
    }
    for mid, (source, target, points, exit_x, entry_x) in routes.items():
        if mid in cells:
            landing_edge(cells[mid], source, target, points, exit_x, entry_x)
    actual_style(cells["e:factory->room#0"], exitY="0", entryY="0.778")
    actual_style(cells["e:factory->sandbox#0"], exitY="0.5", entryY="0.793")
    actual_style(cells["e:agent->gh#0"], exitY="1", entryY="1")
    for mid, cell in cells.items():
        if mid.startswith("e:"):
            actual_style(cell, fontSize="11", labelWidth="120")
    for mid in ["e:gh->factory#0", "e:factory->sandbox#0", "e:agent->gateway#0"]:
        actual_style(cells[mid], labelWidth="70")
    actual_style(cells["e:agent->gh#0"], labelWidth="200")
    tree.write(path, encoding="utf-8", xml_declaration=True)


def embed_ogenki_fonts(path: Path) -> None:
    data = path.read_text()
    if "data-ogenki-fonts" in data:
        return
    declarations = []
    for family, filename in [("Inter", "Inter-Variable.woff2"), ("Space Grotesk", "SpaceGrotesk-Variable.woff2"), ("JetBrains Mono", "JetBrainsMono-Variable.woff2")]:
        encoded = base64.b64encode((ROOT / f"web/src/assets/fonts/{filename}").read_bytes()).decode()
        declarations.append(
            f"@font-face{{font-family:'{family}';font-style:normal;font-weight:100 900;font-display:swap;"
            f"src:url(data:font/woff2;base64,{encoded}) format('woff2');}}"
        )
    style = f'<defs><style data-ogenki-fonts="true">{"".join(declarations)}</style></defs>'
    opening = re.search(r"<svg\b[^>]*>", data)
    if not opening:
        raise ValueError(f"Cannot add Ogenki fonts to {path}")
    path.write_text(data[: opening.end()] + style + data[opening.end():])


def export_all(binary: str, destination: Path) -> None:
    icons = load_icons()
    for source in OUTPUT.glob("*.drawio"):
        if source.stem == "landing-trust-boundary":
            polish_landing(source)
        elif source.stem == "agent-factory-overview":
            polish_overview(source)
        format_card_labels(source)
        refresh_icons(source, icons)
    sources = sorted(OUTPUT.glob("*.drawio"))
    destination.mkdir(parents=True, exist_ok=True)

    def export(source: Path) -> None:
        run_drawio([
            "-x", "-f", "svg", "--svg-theme", "light", "--embed-svg-images", "--border", "24",
            "-o", str(destination / f"{source.stem}.svg"), str(source),
        ], binary, quiet=True)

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
        embed_ogenki_fonts(source)
        shutil.copyfile(source, OUTPUT / source.name)


def slugify(value: str) -> str:
    value = re.sub(r"[`*_{}\[\]()]", "", value.lower())
    value = re.sub(r"[^a-z0-9]+", "-", value).strip("-")
    return value[:72].strip("-")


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
        for index, match in enumerate(matches, 1):
            source = match.group(1)
            before = text[: match.start()]
            headings = re.findall(r"^#{2,6}\s+(.+?)(?:\s+\{[^}]+\})?$", before, re.MULTILINE)
            title = headings[-1] if headings else relative.name.replace("-", " ").title()
            base = f"{page_slug}-{slugify(title)}"
            slug = base
            suffix = 2
            while slug in used:
                slug = f"{base}-{suffix}"
                suffix += 1
            used.add(slug)
            if source.lstrip().startswith("sequenceDiagram"):
                kind = "sequence"
            elif source.lstrip().startswith("stateDiagram"):
                kind = "state"
            else:
                kind = "flow"
            diagram = Diagram(slug, title, source, page, match, kind)
            diagrams.append(diagram)
            pages[page].append(diagram)
    for diagram in EXTRA:
        diagram.kind = "flow"
        diagrams.append(diagram)
    return diagrams, pages


def style_parts(cell: ET.Element) -> dict[str, str]:
    result: dict[str, str] = {}
    for part in cell.get("style", "").split(";"):
        if "=" in part:
            key, value = part.split("=", 1)
            result[key] = value
    return result


def actual_style(cell: ET.Element, **updates: str) -> None:
    parts = style_parts(cell)
    parts.update(updates)
    cell.set("style", ";".join(f"{key}={value}" for key, value in parts.items()) + ";")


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


def prepare_styles(path: Path) -> None:
    tree = ET.parse(path)
    for wrapper, cell in each_cell(tree.getroot()):
        if cell.get("vertex") != "1":
            continue
        style = style_parts(cell)
        label = label_of(wrapper, cell)
        mid = wrapper.get("mermaidId", "")
        geometry = cell.find("mxGeometry")
        if "shape=umlLifeline" in cell.get("style", ""):
            actual_style(
                cell,
                fillColor="#eef0fa",
                strokeColor="#6a4bd8",
                lifelineColor="#6a4bd8",
                fontColor="#12163a",
                fontFamily="Space Grotesk",
                fontSize="14",
                fontStyle="1",
                strokeWidth="1.5",
                size="100",
                spacingTop="26",
            )
            if geometry is not None:
                geometry.set("width", str(max(150, float(geometry.get("width", "150")))))
        elif mid.startswith("n:") and ("verticalAlign=top" in cell.get("style", "") or "shape=umlFrame" in cell.get("style", "")):
            actual_style(
                cell,
                fillColor="#eceef8",
                strokeColor="#b9bfdc",
                fontColor="#12163a",
                fontFamily="Space Grotesk",
                fontSize="16",
                fontStyle="1",
                strokeWidth="1.25",
                rounded="1",
                arcSize="10",
                spacingTop="7",
            )
        elif mid.startswith("n:"):
            accent, fill = accent_for(label)
            actual_style(
                cell,
                fillColor=fill,
                strokeColor=accent,
                fontColor="#12163a",
                fontFamily="Inter",
                fontSize="16",
                strokeWidth="1.5",
                rounded="1",
                arcSize="12",
                shadow="0",
                spacing="8",
            )
            if geometry is not None and not any(key in style for key in ["shape=cylinder3", "shape=rhombus", "shape=table"]):
                geometry.set("width", str(max(190, float(geometry.get("width", "160")) + 26)))
                geometry.set("height", str(max(72, float(geometry.get("height", "54")) + 18)))
        else:
            actual_style(cell, fontColor="#12163a", fontFamily="Inter")
        if "fontSize" not in style and "text" in cell.get("style", ""):
            actual_style(cell, fontSize="14")
    for wrapper, cell in each_cell(tree.getroot()):
        if cell.get("edge") == "1":
            actual_style(
                cell,
                strokeColor="#545b85",
                fontColor="#545b85",
                fontFamily="Inter",
                fontSize="12",
                strokeWidth="1.5",
                labelBackgroundColor="#fdfdff",
                rounded="1",
                whiteSpace="wrap",
                html="1",
                labelWidth="180",
            )
    for _, cell in each_cell(tree.getroot()):
        style = cell.get("style", "")
        if "aspect=fixed" in style and cell.get("value", "").isdigit():
            actual_style(cell, shape="ellipse", fillColor="#6a4bd8", strokeColor="#6a4bd8", fontColor="#fdfdff", fontSize="12")
        if cell.get("vertex") == "1" and "shape=line" in style:
            actual_style(cell, strokeColor="#6a4bd8")
    tree.write(path, encoding="utf-8", xml_declaration=True)


def absolute_vertices(root: ET.Element) -> list[tuple[float, float, float, float]]:
    cells = {wrapper.get("id"): cell for wrapper, cell in each_cell(root) if wrapper.get("id")}
    boxes: list[tuple[float, float, float, float]] = []

    def visit(cell_id: str, ox: float, oy: float, seen: set[str]) -> None:
        if cell_id in seen:
            return
        cell = cells.get(cell_id)
        if cell is None or cell.get("vertex") != "1":
            return
        geometry = cell.find("mxGeometry")
        if geometry is None:
            return
        x = ox + float(geometry.get("x", "0"))
        y = oy + float(geometry.get("y", "0"))
        width = float(geometry.get("width", "0"))
        height = float(geometry.get("height", "0"))
        boxes.append((x, y, width, height))
        seen = seen | {cell_id}
        for child_id, child in cells.items():
            if child.get("parent") == cell_id:
                visit(child_id, x, y, seen)

    for cell_id, cell in cells.items():
        if cell.get("parent") == "1":
            visit(cell_id, 0, 0, set())
    return boxes


def scale_x(root: ET.Element, factor: float) -> None:
    for geometry in root.iter("mxGeometry"):
        if "x" in geometry.attrib:
            geometry.set("x", str(float(geometry.get("x", "0")) * factor))
        if "width" in geometry.attrib:
            geometry.set("width", str(float(geometry.get("width", "0")) * factor))
    for point in root.iter("mxPoint"):
        if "x" in point.attrib:
            point.set("x", str(float(point.get("x", "0")) * factor))


def normalize(root: ET.Element) -> None:
    boxes = absolute_vertices(root)
    if not boxes:
        return
    min_x = min(x for x, _, _, _ in boxes)
    min_y = min(y for _, y, _, _ in boxes)
    for _, cell in each_cell(root):
        if cell.get("parent") != "1" or cell.get("vertex") != "1":
            continue
        geometry = cell.find("mxGeometry")
        if geometry is not None:
            geometry.set("x", str(float(geometry.get("x", "0")) - min_x + 24))
            geometry.set("y", str(float(geometry.get("y", "0")) - min_y + 24))


def clear_edge_routes(root: ET.Element) -> None:
    for wrapper, cell in each_cell(root):
        if cell.get("edge") != "1":
            continue
        actual_style(cell, edgeStyle="orthogonalEdgeStyle", rounded="1", labelWidth="170")
        parts = style_parts(cell)
        for key in ["exitX", "exitY", "entryX", "entryY"]:
            parts.pop(key, None)
        cell.set("style", ";".join(f"{name}={value}" for name, value in parts.items()) + ";")
        geometry = cell.find("mxGeometry")
        if geometry is not None:
            for child in list(geometry):
                geometry.remove(child)
            geometry.set("relative", "1")


def compact_clusters(root: ET.Element) -> None:
    clusters: list[tuple[ET.Element, ET.Element, float]] = []
    for wrapper, cell in each_cell(root):
        if cell.get("vertex") == "1" and "verticalAlign=top" in cell.get("style", "") and "shape=umlFrame" not in cell.get("style", ""):
            geometry = cell.find("mxGeometry")
            if geometry is not None:
                clusters.append((wrapper, cell, float(geometry.get("y", "0"))))
    for wrapper, cell, _ in clusters:
        children: list[ET.Element] = []
        for child_wrapper, child in each_cell(root):
            if child.get("parent") == wrapper.get("id") and child.get("vertex") == "1":
                children.append(child)
        if len(children) <= 3:
            continue
        for index, child in enumerate(children):
            geometry = child.find("mxGeometry")
            if geometry is None or "verticalAlign=top" in child.get("style", ""):
                continue
            row, column = divmod(index, 3)
            geometry.set("x", str(16 + column * 320))
            geometry.set("y", str(48 + row * 122))
            geometry.set("width", "288")
            geometry.set("height", str(max(88, float(geometry.get("height", "72")))))
        cluster_geometry = cell.find("mxGeometry")
        assert cluster_geometry is not None
        rows = (len(children) + 2) // 3
        cluster_geometry.set("width", "968")
        cluster_geometry.set("height", str(max(160, 48 + rows * 122)))
    top = []
    for wrapper, cell in each_cell(root):
        if cell.get("parent") == "1" and cell.get("vertex") == "1":
            geometry = cell.find("mxGeometry")
            if geometry is not None:
                top.append((cell, float(geometry.get("y", "0"))))
    top.sort(key=lambda item: item[1])
    cursor = 24.0
    for cell, _ in top:
        geometry = cell.find("mxGeometry")
        assert geometry is not None
        geometry.set("x", "24")
        geometry.set("y", str(cursor))
        cursor += float(geometry.get("height", "80")) + 40
    clear_edge_routes(root)


def compact_state(root: ET.Element, narrative: bool = True) -> None:
    nodes: list[tuple[ET.Element, ET.Element, float, float]] = []
    edges: list[tuple[ET.Element, ET.Element]] = []
    for wrapper, cell in each_cell(root):
        geometry = cell.find("mxGeometry")
        if (
            cell.get("vertex") == "1"
            and cell.get("parent") == "1"
            and wrapper.get("mermaidId", "").startswith("n:")
            and geometry is not None
        ):
            nodes.append((wrapper, cell, float(geometry.get("y", "0")), float(geometry.get("x", "0"))))
        elif cell.get("edge") == "1":
            edges.append((wrapper, cell))
    nodes.sort(key=lambda item: (item[2], item[3]))
    if narrative and len(edges) > 20:
        labels = {wrapper.get("id"): clean_text(label_of(wrapper, cell)) for wrapper, cell, _, _ in nodes}
        outgoing: dict[str, list[str]] = {wrapper.get("id", ""): [] for wrapper, _, _, _ in nodes}
        for wrapper, cell in edges:
            source = cell.get("source", "")
            target = labels.get(cell.get("target", ""), cell.get("target", ""))
            condition = clean_text(label_of(wrapper, cell))
            if source in outgoing and target and not target.startswith("[*]"):
                outgoing[source].append(f"→ {target}" + (f" · {condition}" if condition else ""))
        graph_root = root.find(".//root")
        assert graph_root is not None
        for wrapper, _ in edges:
            if wrapper in list(graph_root):
                graph_root.remove(wrapper)
        heights = [24.0, 24.0]
        for index, (wrapper, cell, _, _) in enumerate(nodes):
            state = labels.get(wrapper.get("id", ""), "")
            if not state or state.startswith("[*]"):
                if wrapper in list(graph_root):
                    graph_root.remove(wrapper)
                continue
            transitions = outgoing.get(wrapper.get("id", ""), [])
            value = "\n".join([state, *transitions])
            wrapper.set("label", value)
            wrapper.set("mermaidBaseValue", value)
            column = index % 2
            geometry = cell.find("mxGeometry")
            assert geometry is not None
            height = max(96, 56 + len(transitions) * 42)
            geometry.set("x", str(24 + column * 476))
            geometry.set("y", str(heights[column]))
            geometry.set("width", "440")
            geometry.set("height", str(height))
            heights[column] += height + 28
            actual_style(
                cell, align="left", verticalAlign="top", whiteSpace="wrap", html="1",
                fontSize="14", spacing="12", spacingLeft="48",
            )
        return
    columns = 3
    for index, (wrapper, cell, _, _) in enumerate(nodes):
        row, column = divmod(index, columns)
        geometry = cell.find("mxGeometry")
        assert geometry is not None
        geometry.set("x", str(24 + column * 340))
        geometry.set("y", str(24 + row * 190))
        geometry.set("width", "280")
        geometry.set("height", str(max(88, float(geometry.get("height", "72")))))
    for _, cell in edges:
        actual_style(cell, fontSize="11", labelWidth="150")
    clear_edge_routes(root)


def scale_y_sequence(root: ET.Element, factor: float) -> None:
    scalable_heights = {"umlLifeline", "umlFrame"}
    for wrapper, cell in each_cell(root):
        geometry = cell.find("mxGeometry")
        if geometry is None:
            continue
        if "y" in geometry.attrib:
            geometry.set("y", str(float(geometry.get("y", "0")) * factor))
        if "height" in geometry.attrib and any(shape in cell.get("style", "") for shape in scalable_heights):
            geometry.set("height", str(float(geometry.get("height", "0")) * factor))
    for point in root.iter("mxPoint"):
        if "y" in point.attrib:
            point.set("y", str(float(point.get("y", "0")) * factor))


def resize_sequence(root: ET.Element) -> None:
    lifelines: list[tuple[ET.Element, ET.Element, ET.Element, float, float]] = []
    for wrapper, cell in each_cell(root):
        if cell.get("vertex") == "1" and "shape=umlLifeline" in cell.get("style", ""):
            geometry = cell.find("mxGeometry")
            if geometry is not None:
                x = float(geometry.get("x", "0"))
                width = float(geometry.get("width", "150"))
                lifelines.append((wrapper, cell, geometry, x, x + width / 2))
    lifelines.sort(key=lambda item: item[3])
    count = len(lifelines)
    if not count:
        scale_x(root, 1.0)
        normalize(root)
        return
    target = min(1000, max(560, count * 190))
    gap = 24
    width = (target - gap * (count - 1)) / count
    old_centers = [item[4] for item in lifelines]
    new_centers = [24 + width / 2 + i * (width + gap) for i in range(count)]

    def mapped(value: float) -> float:
        if value <= old_centers[0]:
            return new_centers[0] + value - old_centers[0]
        if value >= old_centers[-1]:
            return new_centers[-1] + value - old_centers[-1]
        for i in range(1, count):
            if value <= old_centers[i]:
                ratio = (value - old_centers[i - 1]) / (old_centers[i] - old_centers[i - 1])
                return new_centers[i - 1] + ratio * (new_centers[i] - new_centers[i - 1])
        return value

    for geometry in root.iter("mxGeometry"):
        if "x" in geometry.attrib:
            geometry.set("x", str(mapped(float(geometry.get("x", "0")))))
    for point in root.iter("mxPoint"):
        if "x" in point.attrib:
            point.set("x", str(mapped(float(point.get("x", "0")))))
    for (_, cell, geometry, _, _), center in zip(lifelines, new_centers):
        geometry.set("x", str(center - width / 2))
        geometry.set("width", str(width))
        actual_style(cell, align="center", spacingLeft="0")

    centers_by_id = {wrapper.get("id"): center for (wrapper, _, _, _, _), center in zip(lifelines, new_centers)}
    for wrapper, cell in each_cell(root):
        if cell.get("edge") != "1":
            continue
        source = centers_by_id.get(cell.get("source", ""))
        target = centers_by_id.get(cell.get("target", ""))
        geometry = cell.find("mxGeometry")
        if geometry is None or source is None or target is None:
            continue
        source_point = geometry.find("mxPoint[@as='sourcePoint']")
        target_point = geometry.find("mxPoint[@as='targetPoint']")
        if source_point is not None:
            source_point.set("x", str(source))
        if target_point is not None:
            target_point.set("x", str(target))
        if source == target:
            points = geometry.find("Array[@as='points']")
            if points is not None:
                for i, point in enumerate(points.findall("mxPoint")):
                    point.set("x", str(source + [34, 46, 34][min(i, 2)]))
    for wrapper, cell in each_cell(root):
        if cell.get("vertex") == "1" and "shape=umlFrame" in cell.get("style", ""):
            geometry = cell.find("mxGeometry")
            if geometry is not None:
                geometry.set("x", "8")
                geometry.set("width", str(target + 32))
            for child_wrapper, child in each_cell(root):
                if child.get("parent") == wrapper.get("id") and "shape=line" in child.get("style", ""):
                    child_geometry = child.find("mxGeometry")
                    if child_geometry is not None:
                        child_geometry.set("width", str(target + 32))
        elif cell.get("vertex") == "1" and "shape=umlLifeline" not in cell.get("style", ""):
            geometry = cell.find("mxGeometry")
            if geometry is None:
                continue
            x = float(geometry.get("x", "0"))
            current = float(geometry.get("width", "200"))
            limit = 640 if wrapper.get("mermaidId", "").startswith("n:note") else 280
            new_width = min(current, limit, max(160, target + 24 - x))
            geometry.set("width", str(new_width))
            geometry.set("x", str(max(16, min(x, target + 24 - new_width))))
            if wrapper.get("mermaidId", "").startswith("n:note"):
                lines = max(1, (len(label_of(wrapper, cell)) + max(1, int(new_width / 9)) - 1) // max(1, int(new_width / 9)))
                geometry.set("height", str(max(88, lines * 24 + 24)))
                actual_style(cell, align="center", spacingLeft="12", whiteSpace="wrap")
    normalize(root)


def load_icons() -> dict[str, str]:
    icons: dict[str, str] = {}

    def svg_data(data: bytes) -> str:
        converter = shutil.which("rsvg-convert")
        if converter:
            result = subprocess.run([converter, "-w", "96"], input=data, capture_output=True, check=True)
            return "data:image/png;base64," + base64.b64encode(result.stdout).decode()
        return "data:image/svg+xml;base64," + base64.b64encode(data).decode()

    for name in ["factory", "github", "chart", "eye", "search", "tools", "person", "shield", "checklist", "cluster", "cube", "tag", "key", "branch", "scale", "scope", "brain"]:
        source = ROOT / f"website/motion/assets/icons/glyphs/{name}.svg"
        root = ET.fromstring(source.read_bytes())
        for parent in root.iter():
            for child in list(parent):
                if child.tag.endswith("metadata"):
                    parent.remove(child)
        data = ET.tostring(root, encoding="utf-8").replace(b"currentColor", b"#1d63b0")
        icons[name] = svg_data(data)
    icons["maku"] = svg_data((ROOT / "docs/assets/brand/svg/maku-mark-light.svg").read_bytes())

    for source in (ROOT / "website/static/images/diagrams/icons").glob("*.png"):
        icons[source.stem] = "data:image/png;base64," + base64.b64encode(source.read_bytes()).decode()
    return icons


def choose_icon(label: str, icons: dict[str, str]) -> str | None:
    low = label.lower()
    rules = [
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
    for words, name in rules:
        if any(word in low for word in words) and name in icons:
            return icons[name]
    return icons.get("tag")


def add_icons(path: Path, icons: dict[str, str]) -> None:
    tree = ET.parse(path)
    root = tree.getroot()
    graph_root = root.find(".//root")
    if graph_root is None:
        return
    additions: list[ET.Element] = []
    for wrapper, cell in list(each_cell(root)):
        if cell.get("vertex") != "1":
            continue
        mid = wrapper.get("mermaidId", "")
        if not mid.startswith("n:") or mid.startswith("n:note"):
            continue
        style = cell.get("style", "")
        if any(shape in style for shape in ["shape=rhombus", "shape=cylinder3", "shape=table", "verticalAlign=top", "shape=umlFrame"]):
            continue
        label = label_of(wrapper, cell)
        icon = choose_icon(label, icons)
        geometry = cell.find("mxGeometry")
        if not icon or geometry is None:
            continue
        width = float(geometry.get("width", "180"))
        height = float(geometry.get("height", "72"))
        if width < 135 or height < 52:
            continue
        icon = icon.replace(";", "%3B", 1)
        size = 26 if "shape=umlLifeline" not in style else 24
        icon_cell = ET.Element(
            "mxCell",
            {
                "id": f"ogenki-icon-{wrapper.get('id')}",
                "value": "",
                "style": f"shape=image;image={icon};imageAspect=0;aspect=fixed;pointerEvents=0;",
                "vertex": "1",
                "parent": wrapper.get("id", "1"),
            },
        )
        if "shape=umlLifeline" in style:
            x, y = (width - size) / 2, 8
        else:
            x, y = 10, (height - size) / 2
            actual_style(cell, align="left", spacingLeft="44", spacingRight="8")
        ET.SubElement(
            icon_cell,
            "mxGeometry",
            {"x": str(x), "y": str(y), "width": str(size), "height": str(size), "as": "geometry"},
        )
        additions.append(icon_cell)
    graph_root.extend(additions)
    tree.write(path, encoding="utf-8", xml_declaration=True)


def refresh_icons(path: Path, icons: dict[str, str]) -> bool:
    tree = ET.parse(path)
    root = tree.getroot()
    icon_cells = {
        cell.get("id"): cell
        for cell in root.iter("mxCell")
        if cell.get("id", "").startswith("ogenki-icon-")
    }
    changed = False
    for wrapper, cell in each_cell(root):
        if cell.get("vertex") != "1":
            continue
        icon_cell = icon_cells.get(f"ogenki-icon-{wrapper.get('id')}")
        if icon_cell is None:
            continue
        icon = choose_icon(label_of(wrapper, cell), icons)
        if not icon:
            continue
        image = icon.replace(";", "%3B", 1)
        if style_parts(icon_cell).get("image") != image:
            actual_style(icon_cell, image=image)
            changed = True
    if changed:
        tree.write(path, encoding="utf-8", xml_declaration=True)
    return changed


def clean_text(value: str) -> str:
    value = html.unescape(value).replace("\n", ", ")
    value = re.sub(r"<br\s*/?>", ", ", value)
    value = re.sub(r"<[^>]+>", " ", value)
    value = re.sub(r"\s+", " ", value).strip()
    return value.replace("[", "(").replace("]", ")")


def alt_text(path: Path, title: str) -> str:
    tree = ET.parse(path)
    labels: dict[str, str] = {}
    edges: list[str] = []
    for wrapper, cell in each_cell(tree.getroot()):
        mid = wrapper.get("mermaidId", "")
        label = clean_text(label_of(wrapper, cell))
        if wrapper.get("id") and label and mid.startswith("n:") and "verticalAlign=top" not in cell.get("style", ""):
            labels[wrapper.get("id", "")] = label
        if cell.get("edge") == "1" and label:
            source = labels.get(cell.get("source", ""), cell.get("source", ""))
            target = labels.get(cell.get("target", ""), cell.get("target", ""))
            if source and target:
                edges.append(f"{source} to {target}: {label}")
    nodes = list(dict.fromkeys(labels.values()))
    details = "; ".join(nodes + edges)
    if len(details) > 400:
        details = details[:397].rstrip() + "..."
    return clean_text(f"{title}. {details}")


def update_pages(pages: dict[Path, list[Diagram]]) -> None:
    for page, diagrams in pages.items():
        text = page.read_text()
        for diagram in reversed(diagrams):
            assert diagram.match is not None
            alt = alt_text(OUTPUT / f"{diagram.slug}.drawio", diagram.title)
            image = f"![{alt}](/images/diagrams/{diagram.slug}.svg)"
            text = text[: diagram.match.start()] + image + text[diagram.match.end():]
        page.write_text(text)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--drawio", default=os.environ.get("DRAWIO", "drawio"))
    parser.add_argument("--export-only", action="store_true")
    parser.add_argument("--update-pages", action="store_true")
    args = parser.parse_args()
    if args.export_only:
        with tempfile.TemporaryDirectory(prefix=".diagram-export-", dir=ROOT / "website") as temporary:
            export_all(args.drawio, Path(temporary))
        print("Exported the draw.io sources to SVG")
        return
    diagrams, pages = discover()
    if not pages:
        raise SystemExit("No Mermaid blocks remain; use --export-only to rebuild the SVGs")
    OUTPUT.mkdir(parents=True, exist_ok=True)
    for old in OUTPUT.glob("*.drawio"):
        old.unlink()
    with tempfile.TemporaryDirectory(prefix=".diagram-build-", dir=ROOT / "website") as temporary:
        work = Path(temporary)
        raw = work / "raw"
        styled = work / "styled"
        laid = work / "laid"
        mmd = work / "mmd"
        for directory in [raw, styled, laid, mmd]:
            directory.mkdir()
        for diagram in diagrams:
            (mmd / f"{diagram.slug}.mmd").write_text(diagram.source + "\n")
        run_drawio(["-x", "-f", "xml", "-o", str(raw), str(mmd)], args.drawio)
        for source in raw.glob("*.xml"):
            target = styled / source.name
            shutil.copyfile(source, target)
            prepare_styles(target)
        flow = work / "flow"
        sequence = work / "sequence"
        flow.mkdir()
        sequence.mkdir()
        for diagram in diagrams:
            source = styled / f"{diagram.slug}.xml"
            shutil.copyfile(source, (flow if diagram.kind == "flow" else sequence) / source.name)
        run_drawio(["-x", "-f", "xml", "--layout", "verticalFlow", "-o", str(laid), str(flow)], args.drawio)
        for diagram in diagrams:
            if diagram.kind != "flow":
                shutil.copyfile(sequence / f"{diagram.slug}.xml", laid / f"{diagram.slug}.xml")
        icons = load_icons()
        for diagram in diagrams:
            source = laid / f"{diagram.slug}.xml"
            tree = ET.parse(source)
            if diagram.kind == "sequence":
                resize_sequence(tree.getroot())
                scale_y_sequence(tree.getroot(), 1.5)
                normalize(tree.getroot())
            else:
                if diagram.kind == "state":
                    compact_state(tree.getroot())
                else:
                    boxes = absolute_vertices(tree.getroot())
                    width = max((x + w for x, _, w, _ in boxes), default=1) - min((x for x, _, _, _ in boxes), default=0)
                    if width > 1200:
                        compact_clusters(tree.getroot())
                    boxes = absolute_vertices(tree.getroot())
                    width = max((x + w for x, _, w, _ in boxes), default=1) - min((x for x, _, _, _ in boxes), default=0)
                    if width > 1200:
                        compact_state(tree.getroot(), narrative=False)
                boxes = absolute_vertices(tree.getroot())
                width = max((x + w for x, _, w, _ in boxes), default=1) - min((x for x, _, _, _ in boxes), default=0)
                factor = max(1.0, min(1.6, 920 / max(width, 1)))
                scale_x(tree.getroot(), factor)
                normalize(tree.getroot())
            tree.write(source, encoding="utf-8", xml_declaration=True)
            add_icons(source, icons)
            shutil.copyfile(source, OUTPUT / f"{diagram.slug}.drawio")
        svg = work / "svg"
        export_all(args.drawio, svg)
    if args.update_pages:
        update_pages(pages)
    print(f"Built {len(diagrams)} Ogenki draw.io diagrams and SVG exports")


if __name__ == "__main__":
    main()
