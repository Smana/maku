// SPDX-License-Identifier: Apache-2.0

// The one form of a date, of money and of a count. Every page goes through here, so one instant or
// amount never reads two ways (web/test/one-form.test.ts refuses a second copy).
//   absoluteTime  "25 Dec, 08:15" in the reader's zone; "25 Dec 2025, 08:15" in another year
//   timeText      "3 h ago" with the absolute form on hover; a future instant is absolute at once
// A value that is not a date is shown as it was sent.
//   dayAgo        "Today", "Yesterday", "3 days ago", then "25 Dec": for a list where the hour is noise
//   usd           "$1,234.57", "under $0.01" for a smaller amount that is not zero; micro-dollars in
//   plural        "1 file", "17,976 files"

import { ago, span } from "./duration";

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const pad = (n: number) => String(n).padStart(2, "0");

// clockTime is the reader's "08:15".
export function clockTime(at: Date | number | string): string {
  const d = new Date(at);
  return isNaN(d.getTime()) ? String(at) : `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// dayText is the reader's "25 Dec", with the year when it is not now's.
export function dayText(iso: string, now: number = Date.now()): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  const year = d.getFullYear() === new Date(now).getFullYear() ? "" : ` ${d.getFullYear()}`;
  return `${d.getDate()} ${MONTHS[d.getMonth()]}${year}`;
}

export function absoluteTime(iso: string, now: number = Date.now()): string {
  return isNaN(Date.parse(iso)) ? iso : `${dayText(iso, now)}, ${clockTime(iso)}`;
}

// utcTime is absoluteTime in UTC, marked so: what a schedule written in UTC means.
export function utcTime(iso: string, now: number = Date.now()): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  const year = d.getUTCFullYear() === new Date(now).getUTCFullYear() ? "" : ` ${d.getUTCFullYear()}`;
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}${year}, ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())} UTC`;
}

function timeNode(iso: string, words: string, now: number): HTMLTimeElement {
  const t = document.createElement("time");
  t.dateTime = iso;
  t.textContent = words;
  if (!isNaN(Date.parse(iso))) t.title = absoluteTime(iso, now);
  return t;
}

export function timeText(iso: string, now: number = Date.now()): HTMLTimeElement {
  const at = Date.parse(iso);
  return timeNode(iso, isNaN(at) || at > now + 60_000 ? absoluteTime(iso, now) : ago(now - at), now);
}

// dayAgo counts the reader's calendar days, not 24-hour spans: 23:50 yesterday is "Yesterday" at 00:10.
export function dayAgo(iso: string, now: number = Date.now()): HTMLTimeElement {
  const midnight = (at: number) => { const d = new Date(at); return Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()); };
  const days = (midnight(now) - midnight(Date.parse(iso))) / 86_400_000;
  const words = days === 0 ? "Today" : days === 1 ? "Yesterday" : days > 1 && days < 7 ? `${days} days ago` : dayText(iso, now);
  return timeNode(iso, words, now);
}

// clockEl is a message's "08:15", the day on hover and for assistive technology: the log's day
// separators carry the date for everyone else.
export function clockEl(iso: string, now: number = Date.now()): HTMLTimeElement {
  const t = timeNode(iso, clockTime(iso), now);
  t.className = "t-time";
  if (t.title) t.setAttribute("aria-label", t.title);
  return t;
}

// setDay puts the day's name first in a message when the message before it was on another day, or when
// it opens the log on a day that is not today; it takes a name that is no longer due away.
export function setDay(msg: HTMLElement, iso: string, before: string | undefined, now: number = Date.now()): void {
  const day = dayText(iso, now);
  const due = day !== (before === undefined ? dayText(new Date(now).toISOString(), now) : dayText(before, now));
  const have = msg.querySelector<HTMLElement>(":scope > .day-sep");
  if (!due) { have?.remove(); return; }
  if (have) { have.textContent = day; return; }
  const p = document.createElement("p");
  p.className = "day-sep";
  p.textContent = day;
  msg.prepend(p);
}

// timeEl is a duration as a <time>: its words ("span" or "ago"), the instant it counts from as
// datetime and, on hover, in the absolute form. An unreadable instant is left off.
export function timeEl(ms: number, at: string, form: "span" | "ago"): HTMLTimeElement {
  const t = document.createElement("time");
  t.className = "dur"; // one line: app.css keeps "37 d ago" whole
  t.textContent = form === "span" ? span(ms) : ago(ms);
  const d = new Date(at);
  if (!isNaN(d.getTime())) {
    t.dateTime = d.toISOString();
    t.title = absoluteTime(at);
  }
  return t;
}

const dollars = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
const digits = new Intl.NumberFormat("en-US");

// usd is micro-dollars, the wire's unit for money; a caller that holds dollars multiplies by 1e6.
export function usd(microUSD: number): string {
  return microUSD > 0 && microUSD < 10_000 ? "under $0.01" : dollars.format(microUSD / 1e6);
}

export const grouped = (n: number): string => digits.format(n);

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${grouped(n)} ${n === 1 ? one : many}`;
}
