// SPDX-License-Identifier: Apache-2.0
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// The interface-polish pass (2026-10-28): press, focus and hover states, hit areas, concentric
// radii and steady numbers, asserted on the stylesheet the way brand-style.test.ts does.
const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");

/** The bodies of every `@media <query> {…}` block, braces balanced. */
function media(query: string): string {
  const out: string[] = [];
  const head = `@media ${query}`;
  for (let i = css.indexOf(head); i >= 0; i = css.indexOf(head, i + 1)) {
    const open = css.indexOf("{", i);
    let depth = 1, j = open + 1;
    for (; j < css.length && depth; j++) depth += css[j] === "{" ? 1 : css[j] === "}" ? -1 : 0;
    out.push(css.slice(open + 1, j - 1));
  }
  return out.join("\n");
}
/** The stylesheet outside every @media block. */
const outside = (() => {
  let s = css;
  for (;;) {
    const i = s.indexOf("@media");
    if (i < 0) return s;
    const open = s.indexOf("{", i);
    let depth = 1, j = open + 1;
    for (; j < s.length && depth; j++) depth += s[j] === "{" ? 1 : s[j] === "}" ? -1 : 0;
    s = s.slice(0, i) + s.slice(j);
  }
})();
/** The declarations of the first rule in `src` whose selector list is exactly `sel`. */
function decl(src: string, sel: string): string {
  const esc = sel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = src.match(new RegExp(`(?:^|\\n)\\s*${esc}\\s*{([^}]*)}`));
  expect(m, `rule ${sel}`).not.toBeNull();
  return m![1];
}
const phone = media("(max-width: 640px)");
const motionOK = media("(prefers-reduced-motion: no-preference)");

describe("performance", () => {
  it("never transitions all", () => {
    expect(css).not.toMatch(/transition(-property)?:\s*all\b/);
    expect(css).not.toMatch(/will-change:\s*all/);
  });
});

describe("press feedback", () => {
  const press = 'button:active:not(:disabled, [aria-disabled="true"], .now-link, .clip-toggle, .t-more)';
  it("scales a pressed button to .96, only where motion is welcome", () => {
    expect(decl(motionOK, press)).toMatch(/scale:\s*\.96/);
    expect(outside).not.toMatch(/button:active[^{]*{[^}]*scale/);
  });
  it("leaves the buttons drawn as text lines unscaled: they underline instead", () => {
    expect(decl(outside, ".page-header .now-link:hover")).toMatch(/text-decoration:\s*underline/);
    expect(decl(outside, ".clip-toggle:hover")).toMatch(/text-decoration:\s*underline/);
    expect(decl(outside, ".t-more:hover")).toMatch(/text-decoration:\s*underline/);
  });
});

describe("focus", () => {
  it("rings every focused link in the ring token, like the buttons", () => {
    const a = decl(outside, "a:focus-visible");
    expect(a).toMatch(/outline:\s*2px solid var\(--ring\)/);
    expect(a).toMatch(/outline-offset:\s*2px/);
  });
});

describe("hover", () => {
  it("lifts an unchecked delivery segment toward the foreground", () => {
    expect(decl(outside, ".seg input:not(:checked, :disabled):hover + span")).toMatch(/color:\s*var\(--foreground\)/);
  });
  // A disabled segment keeps the muted token's 4.5:1 (an opacity fade fell to 3:1 in Day) and
  // says "not now" by its cursor and a dashed edge.
  it("marks a disabled delivery segment without fading its text", () => {
    const span = decl(outside, ".seg input:disabled + span");
    expect(span).not.toMatch(/opacity/);
    expect(span).toMatch(/color:\s*var\(--muted-foreground\)/);
    expect(decl(outside, ".seg input:disabled")).toMatch(/cursor:\s*not-allowed/);
  });
  it("darkens a muted fold toggle on hover, with a colour-only transition", () => {
    const sel = ".session > summary, .cli-setup > summary, .fold > summary, .step-calls > summary, .controls .advanced > summary, .approval-json > summary";
    expect(decl(outside, sel)).toMatch(/transition-property:\s*color;/);
    expect(decl(outside, sel.split(", ").map((s) => `${s}:hover`).join(", "))).toMatch(/color:\s*var\(--foreground\)/);
  });
  it("fades the fork toolbar in rather than popping it", () => {
    expect(decl(outside, ".row-tools")).toMatch(/transition-property:\s*opacity/);
  });
});

describe("hit areas", () => {
  it("sets a 40 px target, 44 px on a phone", () => {
    expect(decl(outside, ":root")).toMatch(/--hit:\s*40px/);
    expect(decl(phone, ":root")).toMatch(/--hit:\s*44px/);
  });
  it("extends the small standalone controls with a centred pseudo-element of --hit", () => {
    const small = ".theme-toggle, .fork-here, .clip-toggle, .t-more, .cli-setup > summary";
    expect(decl(outside, small)).toMatch(/position:\s*relative/);
    const after = decl(outside, `${small}, a.mode-badge, a.state-pill`.split(", ").map((s) => `${s}::after`).join(", "));
    expect(after).toMatch(/content:\s*""/);
    expect(after).toMatch(/position:\s*absolute/);
    expect(after).toMatch(/inset:\s*min\(0px,\s*\(100% - var\(--hit\)\) \/ 2\)/);
  });
  it("gives the dock's delivery segments a taller radio than their pill", () => {
    expect(decl(outside, ".seg input")).toMatch(/inset:\s*-6px 0/);
    expect(decl(phone, ".seg input")).toMatch(/inset:\s*-8px 0/);
  });
  it("makes the session toggle a 40 px target inside the dock's gaps", () => {
    expect(decl(outside, ".session > summary")).toMatch(/padding-block:\s*6px/);
    expect(decl(outside, ".session > summary::after")).toMatch(/inset:\s*-4px -8px/);
  });
  it("grows the chip links and the Needs-you pill to their half of the row gap", () => {
    expect(decl(outside, ".page-header .chip a::after")).toMatch(/inset:\s*-5px -2px/);
    expect(decl(outside, ".page-header .needs-pill::after")).toMatch(/inset:\s*-3px 0/);
    expect(decl(phone, ".page-header .needs-pill::after")).toMatch(/inset:\s*-8px 0/);
  });
  it("gives each button beside Stop a full target", () => {
    expect(decl(outside, ".page-header button.destructive, .band-stop button")).toMatch(/min-height:\s*var\(--hit\)/);
  });
  it("grows the Now line on a phone, where its clamp would clip a pseudo-element", () => {
    expect(decl(phone, ".page-header .now-link")).toMatch(/padding-block:\s*12px;[^}]*margin-block:\s*-12px/);
  });
  it("sizes the room list's filters to the target", () => {
    expect(decl(outside, ".list-tools label, .list-tools select, .list-tools button")).toMatch(/min-height:\s*var\(--hit\)/);
  });
  // jsdom has no layout: these hold the rules; the heights are read in a browser on the preview pages.
  it("gives every form control and every fold a full target, at every width", () => {
    const controls = ':is(.settings, .controls, .needs, .composer, .fork, .new-room) :is(button, select, textarea, input:not([type="checkbox"], [type="radio"]))';
    expect(decl(outside, controls)).toMatch(/min-height:\s*var\(--hit\);\s*box-sizing:\s*border-box/);
    expect(css).toContain("\nsummary { padding-block: max(0px, (var(--hit) - 1lh) / 2); }\n");
  });
  it("gives a link alone in a cell a full target", () => {
    expect(css).toMatch(/\n\.settings td > a:only-child,[^{]*{\s*display: inline-flex; align-items: center; min-height: var\(--hit\);/);
  });
  it("grows the lines of a room's log on a phone, and only there", () => {
    expect(decl(phone, ".tool summary")).toMatch(/min-height:\s*var\(--hit\)/);
    expect(decl(phone, "details:is(.fold, .tool-result, .raw-events, .step-calls) > summary")).toMatch(/padding-block:\s*max\(4px/);
    expect(decl(outside, ".tool summary")).not.toMatch(/min-height/);
  });
});

describe("fields and corners", () => {
  it("takes every corner from the radius tokens; a hairline's 2 and 3 px ends stay", () => {
    const literal = [...css.matchAll(/border-radius:\s*(\d+)px\s*;/g)].map((m) => Number(m[1])).filter((n) => n > 3);
    expect(literal).toEqual([]);
  });
  it("puts 8 px between a field's label and its control", () => {
    expect(decl(outside, "label.field")).toMatch(/gap:\s*8px/);
  });
  it("draws a fieldset as a hairline box, never the browser's groove", () => {
    expect(decl(outside, "fieldset")).toMatch(/border:\s*1px solid var\(--border\)/);
  });
});

describe("words on buttons", () => {
  it("start with a capital", () => {
    const src = readdirSync(join(__dirname, "../src")).filter((f) => f.endsWith(".ts"));
    const lower = src.flatMap((f) => [...readFileSync(join(__dirname, "../src", f), "utf8")
      .matchAll(/(?:\b(?:button|confirmButton)\(|el\("(?:button|summary)", \{[^}]*textContent: )"([a-z][^"]*)"/g)].map((m) => `${f}: ${m[1]}`));
    expect(lower).toEqual([]);
  });
});

describe("steady numbers", () => {
  it("sets the strip's counters, the list's cells and the fold counts in tabular numerals", () => {
    for (const sel of [".strip-now", ".rooms th, .rooms td"]) {
      expect(decl(outside, sel), sel).toMatch(/font-variant-numeric:\s*tabular-nums/);
    }
    expect(decl(outside, ".fold > summary, .step-calls > summary, .t-sec")).toMatch(/font-variant-numeric:\s*tabular-nums/);
  });
});

describe("text wrapping", () => {
  it("keeps short UI lines free of orphans", () => {
    expect(decl(outside, ".waiting, .closed, .mark-text, .sys, .hint, .approval-meta, .run-status-words")).toMatch(/text-wrap:\s*pretty/);
  });
});

describe("surfaces", () => {
  it("shapes the approval card as an Ogenki card", () => {
    const a = decl(outside, ".approval");
    expect(a).toMatch(/border-radius:\s*var\(--radius-md\)/);
    expect(a).toMatch(/padding:\s*var\(--space-4\)/);
  });
  it("squares an open call's summary at the body's edge", () => {
    expect(decl(outside, ".tool[open] > summary")).toMatch(/border-radius:\s*calc\(var\(--radius-md\) - 1px\) calc\(var\(--radius-md\) - 1px\) 0 0/);
  });
});

describe("icons", () => {
  it("weights Send's arrow to its bold label and trims the icon side's padding", () => {
    expect(decl(outside, "button.send .icon")).toMatch(/stroke-width:\s*2\.5/);
    expect(decl(outside, "button.send")).toMatch(/padding:\s*0 14px 0 16px/);
  });
  it("keeps Send at the field's resting height, at its bottom edge, however tall the field grows", () => {
    expect(decl(outside, ".composer-write")).toMatch(/align-items:\s*flex-end/);
    expect(decl(outside, "button.send")).toMatch(/block-size:\s*calc\(2 \* var\(--leading-body\) \+ 18px\)/);
  });
  it("keeps Send's busy state at full strength", () => {
    expect(decl(outside, 'button.send[aria-busy="true"]:disabled')).toMatch(/opacity:\s*1/);
  });
});

describe("fork here on touch screens", () => {
  const touch = media("(hover: none), (pointer: coarse)");
  it("is never an invisible tap target: hidden means inert", () => {
    const hidden = decl(outside, ".row-tools");
    expect(hidden).toMatch(/opacity:\s*0/);
    expect(hidden).toMatch(/visibility:\s*hidden/);
    expect(hidden).toMatch(/pointer-events:\s*none/);
    expect(decl(outside, ".row:hover .row-tools, .row:focus-within .row-tools")).toMatch(/visibility:\s*visible/);
  });
  it("is shown on touch, in the flow under the row, clear of the timestamp", () => {
    const bar = decl(touch, ".row-tools");
    expect(bar).toMatch(/position:\s*static/);
    expect(bar).toMatch(/opacity:\s*1/);
    expect(bar).toMatch(/visibility:\s*visible/);
    expect(bar).toMatch(/pointer-events:\s*auto/);
  });
  it("folds behind one 44 px button on touch, and shows no such button elsewhere", () => {
    expect(decl(outside, ".row-more")).toMatch(/display:\s*none/);
    const more = decl(touch, ".row-more");
    expect(more).toMatch(/width:\s*44px/);
    expect(more).toMatch(/height:\s*44px/);
    expect(decl(touch, ".row-tools:not([data-open]) > :not(.row-more)")).toMatch(/display:\s*none/);
  });
  it("hides the keyboard's hints", () => {
    expect(decl(touch, ".view-key, .composer .keys, .page-dock[data-rest] .composer-slash, .keys-button")).toMatch(/display:\s*none/);
  });
});

describe("phone clamps and long tokens", () => {
  it("masks the clamped Now button's padding so no third line shows under the two", () => {
    const b = decl(phone, ".page-header .now-link");
    expect(b).toMatch(/-webkit-line-clamp:\s*2/);
    expect(b).toMatch(/(-webkit-)?mask(-image)?:[^;]*linear-gradient/);
    expect(b).toMatch(/calc\(100%\s*-\s*12px\)/);
  });
  it("wraps a long unbroken token in message prose; pre keeps its own wrapping", () => {
    expect(decl(outside, ".md")).toMatch(/overflow-wrap:\s*anywhere/);
    expect(decl(outside, "pre")).toMatch(/overflow-wrap:\s*anywhere/);
  });
});

// The layout pass (2026-11-06): a phone's first screen goes to the conversation, the lockup
// sits on the title's row, and a wide screen keeps the log, the rail and the composer together.
const wide = media("(min-width: 1100px)");
describe("layout", () => {
  it("lets the header scroll away on a phone, so the chrome never pins two thirds of the screen", () => {
    expect(decl(media("(max-width: 959.98px)"), ".page-header")).toMatch(/position:\s*static/);
  });
  // While a run is live, Stop never leaves the screen: where the header scrolls away, its row stays (pin.ts).
  it("keeps only the row that holds Stop, one line high, under the banner", () => {
    const row = decl(outside, ".band-acts[data-pinned]");
    expect(row).toMatch(/position:\s*fixed;\s*top:\s*var\(--banner-h/);
    expect(row).toMatch(/min-height:\s*57px/);
    expect(row).toMatch(/safe-area-inset-top/);
    expect(decl(outside, ".band-acts[data-pinned] > :not(.needs-pill, .band-stop, :focus)")).toMatch(/display:\s*none/);
    expect(readFileSync(join(__dirname, "../DESIGN.md"), "utf8")).toContain("**Stop when the header scrolls away**");
  });
  it("keeps Send beside the text on a phone rather than a full-width row under it", () => {
    expect(phone).not.toMatch(/\.composer-write\s*{[^}]*flex-direction:\s*column/);
  });
  it("draws the section tabs as tabs: the current one a primary bar and full ink, never a bolder weight", () => {
    const tab = decl(outside, ".section-nav a");
    expect(tab).toMatch(/text-decoration:\s*none/);
    expect(tab).toMatch(/min-height:\s*var\(--hit\)/);
    expect(tab).toMatch(/transition-property:\s*color;/);
    expect(decl(outside, '.section-nav a[aria-current="page"]')).not.toMatch(/font-weight/);
    expect(decl(outside, '.section-nav a[aria-current="page"]::after')).toMatch(/background:\s*var\(--primary\)/);
    expect(decl(outside, ".section-nav a:focus-visible")).toMatch(/outline:\s*2px solid var\(--ring\)/);
    expect(phone).toMatch(/\.section-nav\s*{[^}]*overflow-x:\s*auto/);
  });
  it("takes an empty act notice out of the dock's row, so the theme button keeps its edge", () => {
    expect(decl(outside, ".dock-meta .act-notice:empty")).toMatch(/display:\s*none/);
  });
  // One fold marker for every <details> (DESIGN.md, Folds): a drawn chevron, turned by transform
  // when open, the turn animated only where motion is welcome; no glyph, no native triangle.
  it("marks every fold with one drawn chevron that turns open", () => {
    expect(decl(outside, "summary")).toMatch(/list-style:\s*none/);
    expect(decl(outside, "summary::-webkit-details-marker")).toMatch(/display:\s*none/);
    const mark = decl(outside, "summary::before");
    expect(mark).toMatch(/content:\s*""/);
    expect(mark).toMatch(/border-width:\s*0 1\.5px 1\.5px 0/);
    expect(mark).toMatch(/rotate:\s*-45deg/);
    expect(mark).not.toMatch(/transition/);
    expect(decl(outside, "details[open] > summary::before")).toMatch(/rotate:\s*45deg/);
    expect(decl(motionOK, "summary::before")).toMatch(/transition:\s*rotate 150ms ease-out/);
    expect(css).not.toMatch(/content:\s*"[▸▾▶▼]"/);
  });
  it("keeps the theme button and the connection on one line on a phone", () => {
    const m = decl(phone, ".dock-meta");
    expect(m).toMatch(/flex-wrap:\s*nowrap/);
    expect(decl(phone, ".dock-meta .theme-toggle")).toMatch(/white-space:\s*nowrap/);
    const s = decl(phone, ".page-dock .status");
    expect(s).toMatch(/text-overflow:\s*ellipsis/);
    expect(s).toMatch(/min-width:\s*0/);
  });
  it("aligns the lockup with the title's row, not the middle of the whole header", () => {
    expect(decl(outside, ".brand")).toMatch(/align-self:\s*start/);
  });
  // Slice 2 (2026-12): a 2560 px window drew 2000 px cards and put the rail at the far edge.
  it("caps the conversation at a reading measure on a wide screen, the rail right beside it", () => {
    expect(decl(outside, ":root")).toMatch(/--log-w:\s*72ch/);
    expect(decl(wide, ".room-body")).toMatch(/--log-w:\s*none;\s*--measure:\s*104ch/);
    const body = decl(wide, ".room-body.has-rail");
    expect(body).toMatch(/grid-template-columns:\s*minmax\(0,\s*var\(--measure\)\)\s*360px/);
    expect(body).toMatch(/justify-content:\s*start/);
    expect(decl(wide, ".room-body:not(.has-rail) > *")).toMatch(/max-width:\s*var\(--measure\)/);
  });
  // k3d at 2560 px: the band spanned the whole header while the body stopped at 104ch + the rail,
  // ending 1000 px right of the content. The strip's title and band end where the rail does.
  it("ends the header strip's title and band where the body's rail ends, on a wide screen", () => {
    expect(decl(wide, ".page-header > .strip")).toMatch(/--measure:\s*104ch/);
    expect(decl(wide, ".page-header > .strip > :is(.strip-head, .strip-band)")).toMatch(/max-width:\s*calc\(var\(--measure\)\s*\+\s*360px\)/);
  });
  it("starts the conversation and the composer at the header strip's left edge on a wide screen", () => {
    expect(decl(wide, ".room-body")).toMatch(/padding-left:\s*max\(0px,\s*var\(--strip-x,\s*16px\)\s*-\s*16px\)/);
    expect(decl(wide, ".page-dock")).toMatch(/padding-left:\s*var\(--strip-x,\s*16px\)/);
    const room = readFileSync(join(__dirname, "../src/room.ts"), "utf8");
    expect(room).toMatch(/--strip-x/);
  });
  it("fills the window's height, the dock at the bottom of a short room", () => {
    expect(decl(outside, "#app")).toMatch(/min-height:\s*100dvh/);
    expect(decl(outside, "#app > .page-dock")).toMatch(/margin-top:\s*auto/);
  });
  it("keeps the whole rail reachable between the header and the dock: it scrolls on its own", () => {
    const d = decl(wide, ".room-body.has-rail > .rail");
    expect(d).toMatch(/top:\s*var\(--header-h/);
    expect(d).toMatch(/max-height:\s*calc\(100dvh\s*-\s*var\(--header-h[^)]*\)\s*-\s*var\(--dock-h/);
    expect(d).toMatch(/overflow-y:\s*auto/);
    expect(d).toMatch(/overscroll-behavior:\s*contain/);
    // The padding sits inside the height: content-box put the rail's last 8 px under the dock.
    expect(d).toMatch(/box-sizing:\s*border-box/);
  });
  it("pins the unsandboxed banner with the header, so the rail clears both", () => {
    expect(decl(outside, ".page-header")).toMatch(/top:\s*var\(--banner-h/);
    expect(decl(media("(min-width: 641px)"), ".banner-unsandboxed")).toMatch(/position:\s*sticky;\s*top:\s*0/);
    const room = readFileSync(join(__dirname, "../src/room.ts"), "utf8");
    expect(room).toMatch(/trackPinned\(\{ header, banner: sandbox, dock: footer/);
  });
  it("rests the dock on one 40 px line: no words, no choice, no Send", () => {
    expect(decl(outside, ".page-dock[data-rest] :is(.composer-head, .composer-row, button.send)")).toMatch(/display:\s*none/);
    const field = decl(outside, ".page-dock[data-rest] .composer-write textarea");
    expect(field).toMatch(/min-height:\s*var\(--hit\)/);
    expect(field).toMatch(/max-height:\s*var\(--hit\)/);
    // A phone's resting dock hides the closed session; one a card opened stays.
    expect(decl(phone, ".page-dock[data-rest] > .session:not([open])")).toMatch(/display:\s*none/);
  });
  it("shares the conversation's grid with the composer on a wide screen", () => {
    const d = decl(wide, ".page-dock");
    // The composer is the transcript's text width (the measure less main's 2 x 16 px of padding)...
    expect(d).toMatch(/grid-template-columns:\s*minmax\(0,\s*calc\(var\(--measure\)\s*-\s*32px\)\)\s*360px/);
    // ...then main's 16 px of padding past it, plus the room body's 16 px gap: the meta sits under the rail.
    expect(d).toMatch(/column-gap:\s*32px/);
    expect(d).toMatch(/justify-content:\s*start/);
  });
});

// The appearance pass (2026-11-06): hierarchy from size and opacity, one radius scale, the
// approval card's accent as a bar, the connection as a dot.
describe("appearance", () => {
  it("sets the room title at display size, a heading on a phone", () => {
    expect(decl(phone, ".strip-title")).toMatch(/font-size:\s*var\(--text-heading\)/);
  });
  it("sets a band fact's value at full ink and mutes its name", () => {
    expect(decl(outside, ".page-header .chip")).toMatch(/color:\s*var\(--brand-header-foreground\)/);
    expect(decl(outside, ".page-header .fact-label"))
      .toMatch(/color:\s*color-mix\(in srgb, var\(--brand-header-foreground\) 68%, var\(--brand-header\)\)/);
  });
  // The Now band carries the status's tint now: the status line inside it is words and an icon.
  it("draws the Now band as a panel tinted in the status's tone, its edge whole, the words at full ink", () => {
    const b = decl(outside, ".strip-band");
    expect(b).toMatch(/--band-bg:\s*color-mix\(in srgb, var\(--tone\) 14%, var\(--brand-header\)\)/);
    expect(b).toMatch(/background:\s*var\(--band-bg\)/);
    expect(b).toMatch(/border:\s*1px solid color-mix\(in srgb, var\(--tone\) 60%, var\(--brand-header\)\)/);
    expect(b).not.toMatch(/border-left/);
    expect(decl(outside, ".run-status")).not.toMatch(/background/);
  });
  it("draws the approval card's accent as a straight bar inside the card, not a full outline", () => {
    expect(decl(outside, ".approval")).not.toMatch(/border:\s*1px solid var\(--warning-border\)/);
    expect(css).not.toMatch(/\.approval, \.needs-other li\.need \{\s*border-color/);
    const bar = decl(outside, ".approval::before, .needs-other li.need::before");
    expect(bar).toMatch(/width:\s*3px/);
    expect(bar).toMatch(/background:\s*var\(--warning-border\)/);
    // straight: it starts and ends where the card's 16 px corners do, so it never bends round them
    expect(bar).toMatch(/top:\s*var\(--radius-md\)/);
    expect(bar).toMatch(/bottom:\s*var\(--radius-md\)/);
  });
  it("draws deny as a ghost: no outline until hovered", () => {
    const d = decl(outside, "button.deny");
    expect(d).toMatch(/border-color:\s*transparent/);
    expect(d).toMatch(/background:\s*transparent/);
    expect(decl(outside, "button.deny:hover")).toMatch(/background:\s*color-mix\(in srgb, var\(--destructive\) 10%, transparent\)/);
  });
  it("says the connection with a dot and the UI face, the dot's colour by state", () => {
    const s = decl(outside, ".page-dock .status");
    expect(s).not.toMatch(/monospace/);
    expect(decl(outside, ".page-dock .status::before")).toMatch(/border-radius:\s*50%/);
    expect(decl(outside, '.page-dock[data-status="live"] .status::before')).toMatch(/background:\s*var\(--success\)/);
    expect(decl(outside, '.page-dock[data-status="reconnecting"] .status::before')).toMatch(/background:\s*var\(--warning\)/);
  });
  it("keeps one radius scale: controls, rows and cards", () => {
    const root = decl(outside, ":root");
    expect(root).toMatch(/--radius-control:\s*6px/);
    expect(root).toMatch(/--radius-row:\s*8px/);
    expect(root).toMatch(/--radius-card:\s*12px/);
    expect(decl(outside, ".cli-card")).toMatch(/border-radius:\s*var\(--radius-md\)/);
    expect(decl(outside, ".sk-msg")).toMatch(/border-radius:\s*var\(--radius-md\)/);
  });
});

// The rail at full size (UI review Part 3): state reads from the chip, the ✓ and the lane border,
// never a faded node, so text keeps its contrast.
describe("the rail at full size", () => {
  /** Every rule, anywhere in the sheet, whose selector list names `sel`. */
  const rules = (sel: string) => [...css.matchAll(/([^{}]+){([^{}]*)}/g)]
    .filter((m) => m[1].split(",").map((x) => x.trim()).includes(sel)).map((m) => m[2]);
  it.each([
    '.rail-node[data-state="done"] > .rail-button', '.rail-node[data-state="ghost"] > .rail-button',
    '.rail-node[data-state="ghost"] .rail-button', '.rail-milestone[data-state="ghost"]',
    '.rail-dot[data-state="done"]', ".rail-asked", '.rail-edge[data-state="ghost"] .rail-stroke',
  ])("%s keeps full opacity", (sel) => {
    for (const body of rules(sel)) expect(body).not.toMatch(/opacity:\s*0?\.\d/);
  });
  it("lifts button:disabled's fade off a ghost's (disabled) button", () => {
    expect(decl(outside, '.rail-node[data-state="ghost"] .rail-button')).toMatch(/opacity:\s*1;/);
  });
  it("keeps the ghost edge dashed", () => {
    expect(decl(outside, '.rail-edge[data-state="ghost"] .rail-stroke')).toMatch(/stroke-dasharray/);
  });
  it("sets the persona and meta on the type scale, the glyph at 22 px", () => {
    expect(decl(outside, ".rail-persona")).toMatch(/font-size:\s*var\(--text-body\)/);
    expect(decl(outside, ".rail")).toMatch(/font-size:\s*var\(--text-small\)/);
    const g = decl(outside, ".rail-line .glyph");
    expect(g).toMatch(/width:\s*22px/);
    expect(g).toMatch(/height:\s*22px/);
  });
  it("fades a new mark in with opacity and transform only, and moves nothing under reduced motion", () => {
    const moving = media("(prefers-reduced-motion: no-preference)");
    const m = moving.match(/\.arrive\s*{[^}]*animation:\s*rail-arrive\s+(\d+)ms/);
    expect(m).not.toBeNull();
    expect(Number(m![1])).toBeGreaterThanOrEqual(150);
    expect(Number(m![1])).toBeLessThanOrEqual(200);
    const kf = moving.match(/@keyframes rail-arrive\s*{([^}]*)}/)![1];
    for (const prop of kf.matchAll(/([\w-]+):/g)) expect(["opacity", "transform"]).toContain(prop[1]);
    expect(outside).not.toMatch(/rail-arrive/);
  });
});

describe("the Workflow card lays its facts out as label and value columns (gcp-0, 2026-11-25)", () => {
  it("is a two-column grid whose rows hand their label and value to it", () => {
    expect(decl(outside, ".workflow-head")).toMatch(/display:\s*grid;[^]*grid-template-columns:\s*max-content minmax\(0, 1fr\)/);
    expect(decl(outside, ".workflow-row")).toMatch(/display:\s*contents/);
    expect(decl(outside, ".workflow-head > :not(.workflow-row)")).toMatch(/grid-column:\s*1 \/ -1/);
  });
});

describe("mobile plan footer, focus rings, touch targets and workflow stage polish", () => {
  it("keeps mobile .plan-press clear of .plan-does with safe-area-inset-bottom", () => {
    expect(decl(phone, ".plan-does")).toMatch(/margin:\s*0 16px 24px/);
    const press = decl(phone, ".plan-press");
    expect(press).toMatch(/margin:\s*auto -16px 0/);
    expect(press).toMatch(/env\(safe-area-inset-bottom,\s*0px\)/);
  });
  it.each([".need-ack", ".project-said", ".class-outcome", ".stage-says"])("restores keyboard focus ring on %s", (sel) => {
    const ring = decl(outside, `${sel}:focus-visible`);
    expect(ring).toMatch(/outline:\s*2px solid var\(--ring\)/);
    expect(ring).toMatch(/outline-offset:\s*2px/);
  });
  it("aligns .list-tools .refresh to the left when wrapped on a phone", () => {
    expect(decl(phone, ".list-tools .refresh")).toMatch(/margin-left:\s*0/);
  });
  it("stacks .plan-cost onto its own line under .project-title on a phone", () => {
    const cost = decl(phone, ".plan-cost");
    expect(cost).toMatch(/order:\s*2/);
    expect(cost).toMatch(/flex:\s*1 0 100%/);
    expect(cost).toMatch(/margin-left:\s*0/);
  });
  it("collapses duplicate breadcrumb title and its preceding separator on a phone", () => {
    expect(decl(phone, ".breadcrumb .crumb-dup")).toMatch(/display:\s*none/);
    expect(decl(phone, ".breadcrumb .breadcrumb-step:has(+ .crumb-dup) > .breadcrumb-sep")).toMatch(/display:\s*none/);
  });
  it("highlights .plan-issue summary on hover", () => {
    expect(decl(outside, ".plan-issue summary:hover")).toMatch(/background:\s*color-mix\(in srgb, var\(--primary\) 6%, var\(--card\)\)/);
  });
  it("gives .stop-discard and details.workflow-default > summary full hit targets without a stray outer chevron", () => {
    expect(decl(outside, ".stop-discard")).toMatch(/min-height:\s*var\(--hit\)/);
    expect(decl(outside, "details.workflow-default > summary")).toMatch(/min-height:\s*var\(--hit\)/);
    expect(decl(outside, "details.workflow-default > summary::before")).toMatch(/display:\s*none/);
  });
  it("styles workflow stage chevron, edited badge and reset button with motion gating", () => {
    expect(decl(outside, '.stage-box[aria-expanded="true"] .stage-chevron')).toMatch(/rotate:\s*90deg/);
    expect(decl(motionOK, ".stage-chevron, details.workflow-default > summary .state-pill::after")).toMatch(/transition:\s*rotate 150ms ease-out/);
    expect(decl(outside, ".stage-edited")).toMatch(/border-radius:\s*var\(--radius-pill\)/);
    expect(decl(outside, ".workflow-reset")).toMatch(/min-height:\s*var\(--hit\)/);
  });
});
