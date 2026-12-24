// @vitest-environment node
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { buildSync } from "esbuild";
import { describe, expect, it } from "vitest";

// One source tree, web/src/assets, feeds production (dist/assets), the preview and the demo.
const web = join(__dirname, "..");
const repo = join(web, "..");
const src = join(web, "src", "assets");
const dist = join(repo, "internal", "humanapi", "ui", "dist");

const brand = [
  "svg/maku-mark-light.svg",
  "svg/maku-mark-dark.svg",
  "favicon/favicon.svg",
  "favicon/favicon-16.png",
  "favicon/favicon-32.png",
  "favicon/apple-touch-icon.png",
];
const faces = ["SpaceGrotesk-Variable", "Inter-Variable", "Inter-Variable-Italic", "JetBrainsMono-Variable"].map((n) => `fonts/${n}.woff2`);
const licences = ["space-grotesk", "inter", "jetbrains-mono"].map((n) => `fonts/LICENSE-${n}.txt`);
const fonts = [...faces, ...licences];

function files(dir: string): string[] {
  return readdirSync(dir, { recursive: true, encoding: "utf8" })
    .filter((f) => statSync(join(dir, f)).isFile())
    .map((f) => relative(dir, join(dir, f)).split("\\").join("/"))
    .sort();
}

const read = (...p: string[]) => readFileSync(join(...p));

describe("static assets", () => {
  it("ships only the required source assets byte-for-byte", () => {
    expect(files(src)).toEqual([...brand, ...fonts].sort());
    for (const f of brand) expect(read(src, f).equals(read(repo, "docs", "assets", "brand", f)), f).toBe(true);
    for (const f of faces) expect(read(src, f).subarray(0, 4).toString("latin1"), f).toBe("wOF2");
    for (const l of licences) expect(read(src, l).toString(), l).toContain("SIL Open Font License");
  });

  it("builds into dist/assets: index.html alone at the root, static assets byte-identical and app.css minified", () => {
    expect(readdirSync(dist).sort()).toEqual(["assets", "index.html"]);
    expect(files(join(dist, "assets"))).toEqual(["app.css", "app.js", "theme.js", ...brand, ...fonts].sort());
    for (const f of [...brand, ...fonts]) expect(read(dist, "assets", f).equals(read(src, f)), f).toBe(true);
    const builtCSS = buildSync({ entryPoints: [join(web, "src", "app.css")], minify: true, write: false }).outputFiles[0].contents;
    expect(read(dist, "assets", "app.css").equals(Buffer.from(builtCSS))).toBe(true);
    expect(read(dist, "index.html").equals(read(web, "src", "index.html"))).toBe(true);
  });

  it("sets the theme before the first paint: a small script of this origin, ahead of the stylesheet", () => {
    const html = read(web, "src", "index.html").toString();
    expect(html.indexOf('<script src="/assets/theme.js"></script>')).toBeGreaterThan(0);
    expect(html.indexOf('<script src="/assets/theme.js"></script>')).toBeLessThan(html.indexOf('rel="stylesheet"'));
    expect(html).not.toMatch(/<script(?![^>]*\bsrc=)/); // the CSP allows no inline script
    const js = read(dist, "assets", "theme.js").toString();
    expect(js.length).toBeLessThan(2048); // it blocks the first paint
    const run = (stored: string | null) => {
      const on = new Set<string>();
      const cookies: string[] = [];
      const doc = { documentElement: { classList: { toggle: (c: string, yes: boolean) => { if (yes) on.add(c); } } }, querySelector: () => null, head: null,
        set cookie(v: string) { cookies.push(v); } };
      new Function("document", "localStorage", "matchMedia", js)(doc, { getItem: () => stored }, () => ({ matches: false }));
      return [on.has("dark"), cookies];
    };
    expect(run("dark")).toEqual([true, ["maku-theme=dark; Path=/link; Max-Age=31536000; SameSite=Lax; Secure"]]);
    expect(run("dark; Domain=evil")).toEqual([false, ["maku-theme=system; Path=/link; Max-Age=31536000; SameSite=Lax; Secure"]]);
  });

  const entries: { file: string; base: string; title: string; css: string }[] = [
    { file: "src/index.html", base: "/assets/", title: "Maku", css: "/assets/app.css" },
    { file: "preview/preview.html", base: "/assets/", title: "Maku: room log preview (offline fixture)", css: "/src/app.css" },
    { file: "preview/full.html", base: "/assets/", title: "Maku: room page preview (offline fixture)", css: "/src/app.css" },
    { file: "preview/list.html", base: "/assets/", title: "Maku: room list preview (offline fixture)", css: "/src/app.css" },
    { file: "preview/demo.html", base: "assets/", title: "Maku: live demo", css: "app.css" },
    { file: "preview/landing.html", base: "assets/", title: "Maku: live demo", css: "app.css" },
  ];

  it("references local favicon and font paths in every HTML entry", () => {
    for (const { file, base, title, css } of entries) {
      const html = read(web, file).toString();
      expect(html, file).toContain(`<title>${title}</title>`);
      expect(html, file).toContain(`<link rel="stylesheet" href="${css}">`);
      for (const f of ["favicon/favicon.svg", "favicon/favicon-32.png", "favicon/favicon-16.png", "favicon/apple-touch-icon.png", ...faces.filter((f) => !f.includes("Italic"))]) {
        expect(html, `${file}: ${f}`).toContain(`href="${base}${f}"`);
      }
      const hrefs = [...html.matchAll(/(?:href|src)="([^"]+)"/g)].map((m) => m[1]);
      for (const h of hrefs.filter((h) => h.includes("assets/"))) expect(h.startsWith(base), `${file}: ${h}`).toBe(true);
    }
  });

  it("has no external font or stylesheet request", () => {
    const css = read(web, "src", "app.css").toString();
    expect(css).not.toMatch(/@import|https?:\/\//);
    const urls = [...css.matchAll(/url\("([^"]+)"\)/g)].map((m) => m[1]);
    expect(urls).toEqual(faces.map((f) => `/assets/${f}`));
    for (const { file } of entries) {
      const html = read(web, file).toString();
      // Only tags that fetch: a plain <a href> to another site is navigation, not a request.
      expect(html, file).not.toMatch(/<(?:link|script|img|source|track|iframe|video)\b[^>]*\b(?:href|src)="(?:https?:)?\/\//);
      expect(html, file).not.toMatch(/fonts\.(?:googleapis|gstatic)/);
    }
  });
});
