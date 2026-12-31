import { api, poll, q } from "../core/api.js";
import { elapsedText, firstLine, h, note, plural, spinner } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, log, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { field, folderPicker, pathBox } from "../core/widgets.js";

async function scanView() {
  setStep("old", 0);
  state.bundle = state.bundle || state.info.default_bundle;
  const existing = await api("GET", "/bundle" + q(state.bundle)).catch(() => ({
    exists: false,
  }));
  const box = h("div");
  const input = pathBox(state.bundle, (v) => {
    state.bundle = v || state.info.default_bundle;
    scanView();
  });
  const picker = folderPicker({
    saveMode: true,
    getInitialPath: () => input.value.trim() || state.bundle,
    onSelect: (path) => {
      state.bundle = path;
      scanView();
    },
  });
  show(
    h("h1", {}, "Scan this computer"),
    h(
      "p",
      {},
      "Scans your setup without modifying your system. Only the bundle folder below is written.",
    ),
    h(
      "div",
      { class: "tags", "aria-label": "What Molt looks for" },
      [
        "Languages and runtimes",
        "Installed packages",
        "Editor extensions",
        "Git and SSH settings",
        "Code repositories",
      ].map((t) => h("span", { class: "chip" }, t)),
    ),
    h(
      "div",
      { class: "card" },
      field(
        "Bundle folder",
        h(
          "div",
          { class: "row" },
          input,
          h("button", { type: "button", class: "btn", onclick: picker.toggle }, "Browse"),
        ),
      ),
      picker.el,
      pluginPicker(),
      box,
    ),
  );
  if (existing.exists) {
    const when = existing.machine.scanned_at
      ? new Date(existing.machine.scanned_at).toLocaleString()
      : "earlier";
    box.append(
      note(
        "ok",
        `Existing scan from ${when} (${plural(existing.items.length, "item")}).`,
      ),
    );
    actions(
      h("button", { class: "btn", onclick: () => runScan(box) }, "Rescan"),
      h(
        "button",
        { class: "btn primary", onclick: () => go("health") },
        "Use existing scan",
      ),
    );
  } else {
    actions(
      h(
        "button",
        { class: "btn primary", onclick: () => runScan(box) },
        "Scan this computer",
      ),
    );
  }
}

function pluginPicker() {
  const plugins = state.info.plugins;
  const count = h("span", { class: "muted" });
  const sync = () => {
    count.textContent = state.skip.size
      ? `(${plugins.length - state.skip.size} of ${plugins.length})`
      : "(all)";
  };
  const rows = plugins.map((p) => {
    const cb = h("input", { type: "checkbox", checked: !state.skip.has(p.name) });
    cb.addEventListener("change", () => {
      if (cb.checked) state.skip.delete(p.name);
      else state.skip.add(p.name);
      sync();
    });
    return h(
      "label",
      { class: "item" },
      cb,
      h(
        "span",
        {},
        p.name,
        " ",
        h("span", { class: "v" }, p.version),
        h("div", { class: "muted" }, p.description),
      ),
    );
  });
  sync();
  return h(
    "details",
    { class: "group" },
    h("summary", {}, "What to scan ", count),
    h("div", { class: "items" }, rows),
  );
}

// A scan row's cells: icon, name, detail, time.
const ico = (r) => r.children[0];
const detail = (r) => r.children[2];
const time = (r) => r.children[3];

async function runScan(box) {
  const selected = state.skip.size
    ? state.info.plugins.map((p) => p.name).filter((n) => !state.skip.has(n))
    : state.info.plugins.map((p) => p.name);
  const total = selected.length;
  const list = h("ul", { class: "plain", "aria-live": "polite" });
  const bar = h("i");
  const label = h("span", {}, "Scanning…");
  box.replaceChildren(
    h("div", { class: "row mt" }, spinner(), label),
    h("div", { class: "bar", role: "progressbar" }, bar),
    list,
  );
  actions();

  const rows = {};
  const row = (name) =>
    (rows[name] ||= list.appendChild(
      h(
        "li",
        {},
        h("span", { class: "ico" }),
        h("strong", {}, name),
        h("span", { class: "muted" }),
        h("span", { class: "time" }),
      ),
    ));
  let finished = 0;
  const started = Date.now();
  const tick = () => {
    const secs = Math.round((Date.now() - started) / 1000);
    setStatus(`Scanning ${finished}/${total} · ${secs}s`, true);
  };
  tick();
  const timer = setInterval(tick, 1000);

  try {
    const { id } = await api("POST", "/scan", {
      bundle: state.bundle,
      only: state.skip.size ? selected : undefined,
    });
    const end = await poll(id, (events) => {
      for (const e of events) {
        if (e.kind === "plugin.started") {
          ico(row(e.plugin)).textContent = "…";
          log(`scan ${e.plugin}: started`);
        } else if (e.kind === "plugin.finished") {
          const r = row(e.plugin);
          finished++;
          ico(r).textContent = "✓";
          ico(r).className = "ico ok";
          detail(r).textContent = plural(e.items ?? 0, "item");
          time(r).textContent = elapsedText(e.elapsed_ns);
          bar.style.width = `${Math.round((finished / total) * 100)}%`;
          log(`scan ${e.plugin}: ${plural(e.items ?? 0, "item")}`);
        } else if (e.kind === "plugin.failed") {
          const r = row(e.plugin);
          finished++;
          ico(r).textContent = "!";
          ico(r).className = "ico err";
          detail(r).textContent = firstLine(e.error);
          time(r).textContent = elapsedText(e.elapsed_ns);
          if (e.error.includes("\n") || e.error.length > 140) {
            r.append(
              h(
                "details",
                { class: "more" },
                h("summary", {}, "Details"),
                h("pre", {}, e.error),
              ),
            );
          }
          log(`scan ${e.plugin}: failed\n${e.error}`);
        }
      }
    });
    if (end.status !== "done") throw new Error(end.error || "scan did not finish");
    const r = end.result;
    setStatus(`Scan finished: ${plural(r.items, "item")}`);
    box.replaceChildren(
      note("ok", `Found ${plural(r.items, "item")}.`),
      ...(r.warnings || []).map((w) => note("", w)),
      list,
    );
    actions(
      h("button", { class: "btn", onclick: () => runScan(box) }, "Rescan"),
      h("button", { class: "btn primary", onclick: () => go("health") }, "Health check"),
    );
  } catch (e) {
    setStatus("Scan failed");
    box.replaceChildren(note("err", e.message));
    actions(h("button", { class: "btn", onclick: scanView }, "Back"));
  } finally {
    clearInterval(timer);
  }
}

route("scan", scanView);
