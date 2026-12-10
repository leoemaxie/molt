// The application frame: sidebar, breadcrumb, action bar, status strip, log,
// theme and command palette.

import { $, h } from "./dom.js";
import { state, FLOWS } from "./state.js";
import { go } from "./router.js";

const view = $("#view");
const actionBar = $("#actions");

/** Let a table fill the page height, so only the table scrolls. Call after show(). */
export function fit() {
  view.classList.add("fit");
}

/** Replace the page content. Clears the action bar. */
export function show(...nodes) {
  view.classList.remove("fit");
  view.replaceChildren(...nodes.flat(Infinity).filter((n) => n != null && n !== false));
  actions();
  view.focus({ preventScroll: true });
  view.scrollTop = 0;
}

/** Fill the sticky action bar. Put the primary button last. */
export function actions(...nodes) {
  const list = nodes.flat(Infinity).filter(Boolean);
  actionBar.replaceChildren(...list);
  actionBar.hidden = list.length === 0;
}

// Progress and navigation

export function setStep(flow, index) {
  state.flow = flow;
  state.step = index;
  renderNav();
  renderCrumb();
}

function reachable(flow, index) {
  if (state.flow !== flow) return index === 0;
  return index <= state.step;
}

function renderNav() {
  const nav = $("#nav");
  const items = [];
  for (const [key, flow] of Object.entries(FLOWS)) {
    items.push(h("div", { class: "nav-title" }, flow.title));
    flow.steps.forEach(([label, name], i) => {
      const current = state.flow === key && state.step === i;
      const done = state.flow === key && i < state.step;
      items.push(
        h(
          "button",
          {
            type: "button",
            class: "nav-item" + (done ? " done" : ""),
            "aria-current": current ? "step" : false,
            disabled: !reachable(key, i),
            onclick: () => {
              if (!current) go(name);
            },
          },
          h("span", { class: "n", "aria-hidden": "true" }, done ? "✓" : i + 1),
          label,
        ),
      );
    });
  }
  nav.replaceChildren(...items);
}

function renderCrumb() {
  const crumb = $("#crumb");
  if (!state.flow) {
    crumb.replaceChildren(h("strong", {}, "Home"));
    return;
  }
  const flow = FLOWS[state.flow];
  crumb.replaceChildren(
    flow.title,
    h("span", { class: "sep" }, "/"),
    h("strong", {}, flow.steps[state.step][0]),
  );
}

// Status strip and log

const logLines = [];

export function setStatus(text, busy = false) {
  $("#statusText").textContent = text;
  $("#dot").classList.toggle("busy", busy);
}

/** Add a line to the log drawer. */
export function log(line) {
  const stamp = new Date().toLocaleTimeString([], { hour12: false });
  const text = `${stamp}  ${line}`;
  logLines.push(text);
  if (logLines.length > 500) logLines.shift();
  $("#logBtn").textContent = `Log (${logLines.length})`;
  const dlg = $("#logDlg");
  if (dlg.open) $("#logOut").textContent = logLines.join("\n");
}

$("#logBtn").addEventListener("click", () => {
  $("#logOut").textContent = logLines.join("\n") || "Nothing yet.";
  $("#logDlg").showModal();
});

// Theme: follow the system until the person picks one.

const THEMES = [
  [null, "Auto"],
  ["light", "Light"],
  ["dark", "Dark"],
];
const THEME_KEY = "molt-theme";

function readTheme() {
  try {
    return localStorage.getItem(THEME_KEY) || null;
  } catch {
    return null;
  }
}

function drawThemeControl(theme) {
  $("#theme").replaceChildren(
    ...THEMES.map(([value, label]) =>
      h(
        "button",
        {
          type: "button",
          "aria-pressed": String(value === theme),
          title: value ? `${label} theme` : "Follow the system theme",
          onclick: () => setTheme(value),
        },
        label,
      ),
    ),
  );
}

function setTheme(theme) {
  try {
    if (theme) localStorage.setItem(THEME_KEY, theme);
    else localStorage.removeItem(THEME_KEY);
  } catch {
    /* the choice just will not be remembered */
  }
  if (theme) document.documentElement.dataset.theme = theme;
  else delete document.documentElement.dataset.theme;
  drawThemeControl(theme);
}

setTheme(readTheme());
// Plugins dialog

$("#pluginsBtn").addEventListener("click", showPlugins);

export function showPlugins() {
  $("#pluginsList").replaceChildren(
    h(
      "ul",
      { class: "plain" },
      state.info.plugins.map((p) =>
        h(
          "li",
          {},
          h("strong", {}, p.name),
          h("span", { class: "muted mono" }, `${p.version} · ${p.source}`),
          h("span", {}, p.description),
        ),
      ),
    ),
  );
  $("#pluginsDlg").showModal();
}

// Command palette

function commands() {
  return [
    { label: "Go to Home", run: () => go("home") },
    { label: "Moving out: scan this computer", run: () => go("scan") },
    { label: "Setting up: open a bundle", run: () => go("open") },
    { label: "Setting up: get downloads from my old computer", run: () => go("pull") },
    { label: "Show plugins", run: showPlugins },
    { label: "Show log", run: () => $("#logBtn").click() },
    ...THEMES.map(([value, label]) => ({
      label: `Theme: ${label}`,
      run: () => setTheme(value),
    })),
  ];
}

const dlg = $("#paletteDlg");
const input = $("#paletteInput");
const list = $("#paletteList");
let shown = [];
let selected = 0;

function drawPalette() {
  const term = input.value.trim().toLowerCase();
  shown = commands().filter((c) => c.label.toLowerCase().includes(term));
  selected = Math.min(selected, Math.max(0, shown.length - 1));
  list.replaceChildren(
    ...shown.map((c, i) =>
      h(
        "li",
        {
          role: "option",
          "aria-selected": i === selected ? "true" : "false",
          onclick: () => runCommand(c),
        },
        c.label,
      ),
    ),
  );
}

function runCommand(command) {
  dlg.close();
  if (command) command.run();
}

function openPalette() {
  if (!state.info) return;
  input.value = "";
  selected = 0;
  drawPalette();
  dlg.showModal();
  input.focus();
}

input.addEventListener("input", () => {
  selected = 0;
  drawPalette();
});

input.addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    selected =
      (selected + (e.key === "ArrowDown" ? 1 : -1) + shown.length) % (shown.length || 1);
    drawPalette();
  } else if (e.key === "Enter") {
    e.preventDefault();
    runCommand(shown[selected]);
  }
});

$("#paletteBtn").addEventListener("click", openPalette);

document.addEventListener("keydown", (e) => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    if (dlg.open) dlg.close();
    else openPalette();
  }
});
