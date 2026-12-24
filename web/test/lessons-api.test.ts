// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { actOnLesson, codifyLesson, editLesson, fetchLessons, fetchRoomLessons, teachLesson } from "../src/lessons-api";

const stored = { id: "L-1", text: "Never write &lt;script> or &lt;/b>, !\\[alt](x) or [a]\\: b; 1 &lt; 2 and a < b stay." };
const typed = "Never write <script> or </b>, ![alt](x) or [a]: b; 1 &lt; 2 and a < b stay.";
const answers = (body: unknown) => (async () => new Response(JSON.stringify(body))) as unknown as typeof fetch;

describe("a lesson's text", () => {
  it("reads as it was typed wherever the broker returns it", async () => {
    const one = answers({ lesson: stored, pullRequest: { number: 1 } });
    expect((await fetchLessons("acme/docs", "", answers({ enabled: true, lessons: [stored] }))).lessons![0].text).toBe(typed);
    expect((await fetchRoomLessons("3kq7x2ma", answers({ enabled: true, runs: [{ lessons: [stored] }] }))).runs![0].lessons[0].text).toBe(typed);
    expect((await teachLesson({ repository: "acme/docs", text: "" }, one)).text).toBe(typed);
    expect((await editLesson("acme/docs", 1, { version: 1 }, one)).text).toBe(typed);
    expect((await actOnLesson("acme/docs", 1, { action: "stop" }, one)).text).toBe(typed);
    expect((await codifyLesson("acme/docs", 1, one)).lesson.text).toBe(typed);
  });

  it("undoes the three escapes the broker applies, and knows of no other", () => {
    const go = readFileSync(join(__dirname, "../../internal/factory/sanitize/sanitize.go"), "utf8");
    const defuse = go.slice(go.indexOf("func defuse("));
    expect(defuse).toContain('strings.ReplaceAll(s, "![", `!\\[`)');
    expect(defuse).toContain('strings.ReplaceAll(s, "]:", `]\\:`)');
    expect(defuse).toContain('return "&lt;" + m[1:]');
  });
});
