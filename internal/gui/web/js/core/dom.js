// Small DOM helpers. Text from the machine is always inserted with
// textContent, never as HTML.

export const $ = (selector, root = document) => root.querySelector(selector);

/** Build an element: h("div", { class: "x", onclick }, child, ...). */
export function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === false || v == null) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (v === true) el.setAttribute(k, "");
    else el.setAttribute(k, v);
  }
  for (const kid of kids.flat()) {
    if (kid == null || kid === false) continue;
    el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

let toastTimer;

export function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove("show"), 4000);
}

/** Replace an element's children, skipping false and null like h() does. */
export function fill(el, ...nodes) {
  el.replaceChildren(...nodes.flat(Infinity).filter((n) => n != null && n !== false));
}

export const spinner = () => h("span", { class: "spin" });

/** A message box. kind is "", "ok" or "err". */
export const note = (kind, ...kids) =>
  h("div", { class: `note ${kind}`.trim() }, ...kids);

export const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

export function bytesText(n) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${n.toFixed(i ? 1 : 0)} ${units[i]}`;
}

/** Nanoseconds from an engine event as a short label, such as "1.4 s". */
export function elapsedText(ns) {
  if (!ns) return "";
  const ms = ns / 1e6;
  return ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(1)} s`;
}

/** First line of an error, cut to a readable length. */
export function firstLine(text, max = 140) {
  const line = String(text).split("\n")[0].trim();
  return line.length > max ? line.slice(0, max - 1) + "…" : line;
}
