"use strict";
// Molt GUI. All logic lives in the Go engine; this file only
// draws screens and calls /api. Text from the machine is always inserted with
// textContent, never as HTML.

// The token comes from the URL fragment (browser) or from the page itself (native window).
const token =
  decodeURIComponent(location.hash.slice(1)) ||
  document.querySelector("meta[name=molt-token]")?.content ||
  "";
history.replaceState(null, "", location.pathname); // keep the token out of the address bar
const $ = (s) => document.querySelector(s);
const view = $("#view");
const state = {
  info: null,
  bundle: "",
  plan: null,
  exact: false,
  skip: new Set(),
};

function h(tag, attrs, ...kids) {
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
function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove("show"), 4000);
}

async function api(method, path, body) {
  const res = await fetch("/api" + path, {
    method,
    headers: {
      "X-Molt-Token": token,
      ...(body
        ? { "Content-Type": "application/json" }
        : method !== "GET"
          ? { "Content-Type": "application/json" }
          : {}),
    },
    body: body ? JSON.stringify(body) : method !== "GET" ? "{}" : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}
const q = (p) => "?path=" + encodeURIComponent(p);

function show(...nodes) {
  view.replaceChildren(
    ...nodes.flat(Infinity).filter((n) => n != null && n !== false),
  );
  view.focus({ preventScroll: true });
  window.scrollTo(0, 0);
}

function steps(names, current) {
  const nav = $("#steps");
  if (!names.length) return nav.replaceChildren();
  nav.replaceChildren(
    h(
      "ol",
      { class: "steps-in", style: "list-style:none;margin:0 auto" },
      names.map((n, i) =>
        h(
          "li",
          {
            class: "step " + (i === current ? "on" : i < current ? "done" : ""),
            "aria-current": i === current ? "step" : false,
          },
          h("span", { class: "n", "aria-hidden": "true" }, i < current ? "✓" : i + 1),
          n,
        ),
      ),
    ),
  );
}

const OLD = ["Scan", "Health check", "Choose", "Done"];
const NEW = ["Open bundle", "Review", "Install"];

// Home screen.
function home() {
  steps([], -1);
  show(
    h("h1", {}, "Move your developer setup"),
    h(
      "p",
      {},
      "Molt carries your languages, tools, editor and settings to a new computer, and points out what to fix on the way. Passwords and keys are never copied.",
    ),
    h(
      "div",
      { class: "grid" },
      h(
        "button",
        { class: "card choice", onclick: () => scanView() },
        h("span", { class: "big" }, "I am moving out of this computer"),
        h(
          "span",
          { class: "muted" },
          "Scan this computer, check its health, and save a bundle to carry across.",
        ),
      ),
      h(
        "button",
        { class: "card choice", onclick: () => openView() },
        h("span", { class: "big" }, "I am setting up this computer"),
        h(
          "span",
          { class: "muted" },
          "Open a bundle from your old computer and install everything in it.",
        ),
      ),
    ),
  );
}

// Shared helpers.
async function poll(id, onEvents) {
  let since = 0;
  for (;;) {
    const s = await api("GET", `/jobs/${id}?since=${since}`);
    since = s.next;
    if (s.events && s.events.length) onEvents(s.events);
    if (s.status !== "running") return s;
    await new Promise((r) => setTimeout(r, 400));
  }
}

function pathBox(value, onChange) {
  const input = h("input", {
    type: "text",
    value,
    "aria-label": "Bundle folder",
    spellcheck: "false",
  });
  input.addEventListener("change", () => onChange(input.value.trim()));
  return input;
}

// Old computer: scan, review and share.
async function scanView() {
  steps(OLD, 0);
  state.bundle = state.bundle || state.info.default_bundle;
  const existing = await api("GET", "/bundle" + q(state.bundle)).catch(() => ({
    exists: false,
  }));
  const box = h("div");
  const input = pathBox(state.bundle, (v) => {
    state.bundle = v || state.info.default_bundle;
    scanView();
  });
  const nodes = [
    h("h1", {}, "Scan this computer"),
    h(
      "p",
      {},
      "Molt looks for runtimes, packages, editor extensions, Git settings, SSH settings and your code repositories. It only reads; nothing on this computer changes except the bundle folder.",
    ),
    h(
      "div",
      { class: "card" },
      h(
        "label",
        {},
        h("div", { class: "muted" }, "Save the bundle in this folder"),
        h("div", { class: "row" }, input),
      ),
      pluginPicker(),
      box,
    ),
  ];
  if (existing.exists) {
    const when = existing.machine.scanned_at
      ? new Date(existing.machine.scanned_at).toLocaleString()
      : "earlier";
    box.append(
      h(
        "div",
        { class: "note ok" },
        `A scan from ${when} is already here: ${existing.items.length} items.`,
      ),
      h(
        "div",
        { class: "row" },
        h("button", { class: "btn primary", onclick: healthView }, "Use it"),
        h(
          "button",
          { class: "btn", onclick: () => runScan(box) },
          "Scan again",
        ),
      ),
    );
  } else {
    box.append(
      h(
        "div",
        { class: "row", style: "margin-top:12px" },
        h(
          "button",
          { class: "btn primary", onclick: () => runScan(box) },
          "Scan this computer",
        ),
      ),
    );
  }
  show(...nodes);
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
    const cb = h("input", {
      type: "checkbox",
      checked: !state.skip.has(p.name),
    });
    cb.addEventListener("change", () => {
      cb.checked ? state.skip.delete(p.name) : state.skip.add(p.name);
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
    { class: "group", style: "margin-top:10px" },
    h("summary", {}, "Choose what to scan ", count),
    h("div", { class: "items" }, rows),
  );
}

async function runScan(box) {
  const list = h("ul", { class: "plain", "aria-live": "polite" });
  box.replaceChildren(
    h(
      "div",
      { class: "row", style: "margin-top:12px" },
      h("span", { class: "spin" }),
      "Scanning...",
    ),
    list,
  );
  const rows = {};
  const row = (name) =>
    (rows[name] ||= list.appendChild(
      h(
        "li",
        {},
        h("span", { class: "ico" }),
        h("strong", {}, name),
        h("span", { class: "muted" }),
      ),
    ));
  try {
    const { id } = await api("POST", "/scan", {
      bundle: state.bundle,
      only: state.skip.size
        ? state.info.plugins
            .map((p) => p.name)
            .filter((n) => !state.skip.has(n))
        : undefined,
    });
    const end = await poll(id, (evs) => {
      for (const e of evs) {
        if (e.kind === "plugin.started") {
          const r = row(e.plugin);
          r.firstChild.textContent = "...";
        }
        if (e.kind === "plugin.finished") {
          const r = row(e.plugin);
          r.firstChild.textContent = "✓";
          r.lastChild.textContent = `${e.items} items`;
        }
        if (e.kind === "plugin.failed") {
          const r = row(e.plugin);
          r.firstChild.textContent = "!";
          r.lastChild.textContent = e.error;
        }
      }
    });
    if (end.status !== "done")
      throw new Error(end.error || "scan did not finish");
    const r = end.result;
    box.replaceChildren(
      h("div", { class: "note ok" }, `Found ${r.items} items.`),
      ...(r.warnings || []).map((w) => h("div", { class: "note" }, w)),
      list,
      h(
        "div",
        { class: "row" },
        h(
          "button",
          { class: "btn primary", onclick: healthView },
          "Continue to health check",
        ),
      ),
    );
  } catch (e) {
    box.replaceChildren(
      h("div", { class: "note err" }, e.message),
      h("button", { class: "btn", onclick: scanView }, "Back"),
    );
  }
}

async function healthView() {
  steps(OLD, 1);
  show(
    h("h1", {}, "Health check"),
    h(
      "p",
      {},
      h("span", { class: "spin" }),
      " Looking for things to fix before you leave...",
    ),
  );
  try {
    const { report, live } = await api("GET", "/doctor" + q(state.bundle));
    const sev = { error: 3, warning: 2, info: 1 };
    const fs = [...report.findings].sort(
      (a, b) => sev[b.severity] - sev[a.severity],
    );
    show(
      h("h1", {}, "Health check"),
      h(
        "p",
        {},
        fs.length
          ? "Fix what you can before wiping this computer. Work that exists only here is the most important."
          : "Nothing needs fixing. This computer looks healthy.",
      ),
      h(
        "div",
        {},
        ["error", "warning", "info"]
          .filter((k) => report.counts[k])
          .map((k) =>
            h(
              "span",
              { class: "chip " + k },
              `${report.counts[k]} ${k === "error" ? "need action" : k === "warning" ? "worth a look" : "for your information"}`,
            ),
          ),
      ),
      fs.map((f) =>
        h(
          "div",
          { class: "finding " + f.severity },
          h("h3", {}, f.title),
          f.detail && h("div", {}, f.detail),
          f.location && h("div", { class: "mono muted" }, f.location),
          f.fix && h("div", { class: "fix" }, "What to do: ", f.fix),
        ),
      ),
      !live &&
        h(
          "div",
          { class: "note" },
          "This bundle was scanned on another computer, so checks that need the live machine were skipped.",
        ),
      ...(report.warnings || []).map((w) => h("div", { class: "note" }, w)),
      h(
        "div",
        { class: "row" },
        h("button", { class: "btn primary", onclick: chooseView }, "Continue"),
        h("button", { class: "btn", onclick: healthView }, "Check again"),
      ),
    );
  } catch (e) {
    show(
      h("div", { class: "note err" }, e.message),
      h("button", { class: "btn", onclick: scanView }, "Back"),
    );
  }
}

async function chooseView() {
  steps(OLD, 2);
  let b;
  try {
    b = await api("GET", "/bundle" + q(state.bundle));
  } catch (e) {
    return toast(e.message);
  }
  const inc = Object.fromEntries(b.items.map((i) => [i.ID || i.id, i.include]));
  const counter = h("strong");
  const updateCount = () => {
    counter.textContent = `${Object.values(inc).filter(Boolean).length} of ${b.items.length} selected`;
  };
  let pending = {},
    timer;
  const save = (ids, value) => {
    for (const id of ids) {
      inc[id] = value;
      pending[id] = value;
    }
    updateCount();
    clearTimeout(timer);
    timer = setTimeout(async () => {
      const batch = pending;
      pending = {};
      try {
        await api("PUT", "/bundle/selection" + q(state.bundle), {
          include: batch,
        });
      } catch (e) {
        toast("Could not save: " + e.message);
      }
    }, 300);
  };
  const boxes = new Map();
  const groups = {};
  for (const it of b.items) (groups[it.plugin] ||= []).push(it);
  const search = h("input", {
    type: "search",
    placeholder: "Search items",
    "aria-label": "Search items",
  });
  const groupEls = Object.keys(groups)
    .sort()
    .map((plugin) => {
      const items = groups[plugin];
      const master = h("input", {
        type: "checkbox",
        "aria-label": `Select all in ${plugin}`,
      });
      const sync = () => {
        const n = items.filter((i) => inc[i.id]).length;
        master.checked = n === items.length;
        master.indeterminate = n > 0 && n < items.length;
      };
      master.addEventListener("click", (e) => e.stopPropagation());
      master.addEventListener("change", () => {
        save(
          items.map((i) => i.id),
          master.checked,
        );
        items.forEach((i) => (boxes.get(i.id).checked = master.checked));
        sync();
      });
      const rows = items.map((it) => {
        const cb = h("input", { type: "checkbox", checked: it.include });
        boxes.set(it.id, cb);
        cb.addEventListener("change", () => {
          save([it.id], cb.checked);
          sync();
        });
        return h(
          "label",
          { class: "item", "data-q": (it.name + " " + it.kind).toLowerCase() },
          cb,
          h(
            "span",
            {},
            it.name,
            " ",
            h(
              "span",
              { class: "v" },
              [it.version, it.kind].filter(Boolean).join(" · "),
            ),
            it.note && h("div", { class: "muted" }, it.note),
          ),
        );
      });
      sync();
      return h(
        "details",
        { class: "group", open: items.length <= 12 },
        h(
          "summary",
          {},
          master,
          plugin,
          h("span", { class: "muted" }, `(${items.length})`),
        ),
        h("div", { class: "items" }, rows),
      );
    });
  search.addEventListener("input", () => {
    const t = search.value.trim().toLowerCase();
    document
      .querySelectorAll("label.item")
      .forEach((l) => (l.hidden = t && !l.dataset.q.includes(t)));
    if (t)
      document
        .querySelectorAll("details.group")
        .forEach((d) => (d.open = true));
  });
  updateCount();
  show(
    h("h1", {}, "Choose what to take"),
    h(
      "p",
      {},
      "Untick anything you do not want on the new computer. Your choice is saved as you go.",
    ),
    h("div", { class: "row spread" }, search, counter),
    ...groupEls,
    h(
      "div",
      { class: "row", style: "margin-top:16px" },
      h("button", { class: "btn primary", onclick: doneOldView }, "Finish"),
    ),
  );
}

function doneOldView() {
  steps(OLD, 3);
  const path = h("code", { class: "mono" }, state.bundle);
  show(
    h("h1", {}, "Your bundle is ready"),
    h(
      "div",
      { class: "card" },
      h("p", {}, "It is saved in this folder:"),
      path,
      h(
        "div",
        { class: "row", style: "margin-top:10px" },
        h(
          "button",
          {
            class: "btn",
            onclick: () =>
              navigator.clipboard
                ?.writeText(state.bundle)
                .then(() => toast("Path copied")),
          },
          "Copy path",
        ),
      ),
    ),
    h("h2", { style: "margin-top:20px" }, "On the new computer"),
    h(
      "ol",
      {},
      h(
        "li",
        {},
        'Copy the whole folder to a USB drive, or use "Share downloads over Wi-Fi" below, which sends the bundle too.',
      ),
      h(
        "li",
        {},
        'Install Molt, then run the same app and choose "I am setting up this computer".',
      ),
      h("li", {}, "Open the folder and follow the steps."),
    ),
    h(
      "p",
      { class: "muted" },
      "The bundle holds settings and lists of what you have installed. It never holds passwords, tokens or private keys.",
    ),
    h(
      "div",
      { class: "row" },
      h(
        "button",
        { class: "btn primary", onclick: shareView },
        "Share over Wi-Fi",
      ),
      h("button", { class: "btn", onclick: chooseView }, "Back"),
      h("button", { class: "btn", onclick: home }, "Start over"),
    ),
    h(
      "p",
      { class: "muted" },
      "Sharing sends the bundle and package caches (npm, pip, Go and more) straight to the new computer, so nothing needs a USB drive and you do not download packages twice.",
    ),
  );
}

function bytesText(n) {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) {
    n /= 1024;
    i++;
  }
  return `${n.toFixed(i ? 1 : 0)} ${u[i]}`;
}

async function shareView() {
  steps(OLD, 3);
  const box = h("div");
  show(h("h1", {}, "Share over Wi-Fi"), box);
  const render = (st) => {
    if (!st.running) {
      box.replaceChildren(
        h(
          "p",
          {},
          "Both computers must be on the same Wi-Fi or cable network. Molt shares only the folders listed in the bundle, read only, and only to a computer that has the code.",
        ),
        h(
          "div",
          { class: "row" },
          h(
            "button",
            { class: "btn primary", onclick: start },
            "Start sharing",
          ),
          h("button", { class: "btn", onclick: doneOldView }, "Back"),
        ),
      );
      return;
    }
    const addr = st.addresses?.[0] || "this-computer:" + st.port;
    box.replaceChildren(
      ...[
        h(
          "div",
          { class: "note ok" },
          "Sharing is on. Keep Molt open until the new computer has finished.",
        ),
        h(
          "div",
          { class: "card" },
          h(
            "div",
            { class: "muted" },
            'On the new computer, open Molt, choose "I am setting up this computer", then "Get downloads from my old computer", and type:',
          ),
          h(
            "div",
            {},
            h("span", { class: "muted" }, "Address "),
            h("code", { class: "mono big" }, addr),
          ),
          h(
            "div",
            {},
            h("span", { class: "muted" }, "Code "),
            h("code", { class: "mono big" }, st.code),
          ),
        ),
        st.addresses?.length > 1 &&
          h(
            "p",
            { class: "muted" },
            "Other addresses to try: " + st.addresses.slice(1).join(", "),
          ),
        h("h2", {}, "Being shared"),
        h(
          "ul",
          { class: "plain" },
          [
            { name: "Your Molt bundle", path: state.bundle, files: null },
            ...(st.shares || []),
          ].map((x) =>
            h(
              "li",
              {},
              h("span", { class: "ico" }, "↗"),
              h(
                "span",
                {},
                x.name,
                h(
                  "div",
                  { class: "muted" },
                  x.files == null
                    ? x.path
                    : `${x.path} · ${x.files} files · ${bytesText(x.bytes)}`,
                ),
              ),
            ),
          ),
        ),
        h(
          "div",
          { class: "row" },
          h("button", { class: "btn", onclick: stop }, "Stop sharing"),
          h("button", { class: "btn", onclick: doneOldView }, "Back"),
        ),
      ].filter(Boolean),
    );
  };
  const start = async () => {
    try {
      render(await api("POST", "/share/start", { bundle: state.bundle }));
    } catch (e) {
      toast(e.message);
    }
  };
  const stop = async () => {
    try {
      render(await api("POST", "/share/stop"));
    } catch (e) {
      toast(e.message);
    }
  };
  try {
    render(await api("GET", "/share"));
  } catch (e) {
    box.replaceChildren(h("div", { class: "note err" }, e.message));
  }
}

// New computer: plan, apply and fetch.
async function openView(message) {
  steps(NEW, 0);
  state.bundle = state.bundle || state.info.default_bundle;
  const result = h("div");
  const input = pathBox(state.bundle, (v) => (state.bundle = v));
  const picker = h("div");
  const open = async () => {
    state.bundle = input.value.trim() || state.info.default_bundle;
    result.replaceChildren(h("span", { class: "spin" }));
    try {
      const b = await api("GET", "/bundle" + q(state.bundle));
      if (!b.exists)
        return result.replaceChildren(
          h(
            "div",
            { class: "note err" },
            "No bundle in this folder. Choose the folder that holds molt.toml.",
          ),
        );
      const m = b.machine;
      result.replaceChildren(
        h(
          "div",
          { class: "note ok" },
          `Scanned on ${m.hostname || "another computer"} (${m.os}, ${m.arch}), ${b.items.length} items, ${b.items.filter((i) => i.include).length} selected.`,
        ),
        m.os !== state.info.os &&
          h(
            "div",
            { class: "note" },
            `This bundle came from ${m.os} and this computer runs ${state.info.os}. Moves between systems are not supported yet, so some steps will not work.`,
          ),
        h(
          "div",
          { class: "row" },
          h(
            "button",
            { class: "btn primary", onclick: reviewView },
            "Review the plan",
          ),
        ),
      );
    } catch (e) {
      result.replaceChildren(h("div", { class: "note err" }, e.message));
    }
  };
  const browse = async (p) => {
    try {
      const d = await api("GET", "/fs" + (p ? q(p) : ""));
      picker.replaceChildren(
        h(
          "div",
          { class: "picker", role: "list" },
          d.parent &&
            h(
              "button",
              { onclick: () => browse(d.parent) },
              "↑ ",
              "Up one folder",
            ),
          d.dirs.map((x) =>
            h(
              "button",
              {
                onclick: () =>
                  x.bundle
                    ? ((input.value = x.path), picker.replaceChildren(), open())
                    : browse(x.path),
              },
              "📁 ",
              x.name,
              x.bundle &&
                h(
                  "span",
                  { class: "chip ok", style: "margin-left:auto" },
                  "bundle",
                ),
            ),
          ),
          !d.dirs.length &&
            h(
              "div",
              { class: "muted", style: "padding:10px" },
              "No folders here.",
            ),
        ),
        d.is_bundle &&
          h(
            "div",
            { class: "row", style: "margin-top:8px" },
            h(
              "button",
              {
                class: "btn",
                onclick: () => {
                  input.value = d.path;
                  picker.replaceChildren();
                  open();
                },
              },
              "Use this folder",
            ),
          ),
      );
    } catch (e) {
      toast(e.message);
    }
  };
  show(
    h("h1", {}, "Open your bundle"),
    h("p", {}, "Choose the folder you copied from your old computer."),
    message && h("div", { class: "note err" }, message),
    h(
      "div",
      { class: "card" },
      h(
        "div",
        { class: "row" },
        input,
        h("button", { class: "btn", onclick: () => browse("") }, "Browse"),
        h("button", { class: "btn primary", onclick: open }, "Open"),
      ),
      picker,
      result,
    ),
    h(
      "div",
      { class: "row", style: "margin-top:12px" },
      h("button", { class: "btn", onclick: home }, "Back"),
      h(
        "button",
        { class: "btn", onclick: pullView },
        "Get downloads from my old computer",
      ),
    ),
  );
  if ((await api("GET", "/bundle" + q(state.bundle)).catch(() => ({}))).exists)
    open();
}

async function pullView() {
  steps(NEW, 0);
  const addr = h("input", {
    type: "text",
    placeholder: "192.168.1.20:5050",
    "aria-label": "Address",
    spellcheck: "false",
  });
  const code = h("input", {
    type: "text",
    placeholder: "XXXX-XXXX-XXXX-XXXX-XXXX-XXXX",
    "aria-label": "Code",
    spellcheck: "false",
    autocomplete: "off",
  });
  const out = h("div");
  const found = h("div");
  const find = async () => {
    found.replaceChildren(
      h("span", { class: "spin" }),
      " Looking on this network...",
    );
    try {
      const { found: list } = await api("POST", "/pull/find");
      if (!list.length)
        return found.replaceChildren(
          h(
            "div",
            { class: "note" },
            'No computer found. On the old computer choose "Share over Wi-Fi", check that both are on the same Wi-Fi, and allow Molt through the firewall if Windows asks. You can also type the address it shows.',
          ),
        );
      if (list.length === 1) {
        addr.value = list[0].address;
        return found.replaceChildren(
          h(
            "div",
            { class: "note ok" },
            `Found ${list[0].name}. Now type the code it shows.`,
          ),
        );
      }
      found.replaceChildren(
        h("div", {}, "More than one computer is sharing. Pick yours:"),
        h(
          "div",
          { class: "row" },
          list.map((f) =>
            h(
              "button",
              {
                class: "btn",
                onclick: () => {
                  addr.value = f.address;
                  found.replaceChildren(
                    h(
                      "div",
                      { class: "note ok" },
                      `Chose ${f.name}. Now type the code it shows.`,
                    ),
                  );
                },
              },
              f.name,
            ),
          ),
        ),
      );
    } catch (e) {
      found.replaceChildren(h("div", { class: "note err" }, e.message));
    }
  };
  const connect = async () => {
    out.replaceChildren(h("span", { class: "spin" }), " Connecting...");
    try {
      const l = await api("POST", "/pull/list", {
        address: addr.value.trim(),
        code: code.value.trim(),
        bundle: state.bundle,
      });
      const checks = new Map();
      const rows = l.shares.map((x) => {
        const cb = h("input", {
          type: "checkbox",
          checked: !x.error,
          disabled: !!x.error,
        });
        checks.set(x.name, cb);
        return h(
          "label",
          { class: "item" },
          cb,
          h(
            "span",
            {},
            x.name === "bundle"
              ? "Your Molt bundle (the list of what to install)"
              : x.name,
            " ",
            h(
              "span",
              { class: "v" },
              `${x.files} files · ${bytesText(x.bytes)}`,
            ),
            h("div", { class: "muted" }, x.error || `goes to ${x.dest}`),
          ),
        );
      });
      const go = (dry) =>
        runPull(
          addr.value.trim(),
          code.value.trim(),
          [...checks].filter(([, c]) => c.checked).map(([n]) => n),
          dry,
        );
      out.replaceChildren(
        h("div", { class: "note ok" }, `Connected to ${l.name}.`),
        h("div", { class: "items" }, rows),
        h(
          "div",
          { class: "row" },
          h(
            "button",
            { class: "btn primary", onclick: () => go(false) },
            "Copy to this computer",
          ),
          h(
            "button",
            { class: "btn", onclick: () => go(true) },
            "Practice run",
          ),
        ),
      );
    } catch (e) {
      out.replaceChildren(h("div", { class: "note err" }, e.message));
    }
  };
  show(
    h("h1", {}, "Get downloads from my old computer"),
    h(
      "p",
      {},
      'On the old computer, choose "Share over Wi-Fi". Then find it here, or type the address and code it shows. Files already here and identical are skipped.',
    ),
    h(
      "div",
      { class: "card" },
      h(
        "div",
        { class: "row" },
        h("button", { class: "btn", onclick: find }, "Find my old computer"),
      ),
      found,
      h("label", {}, h("div", { class: "muted" }, "Address"), addr),
      h("label", {}, h("div", { class: "muted" }, "Code"), code),
      h(
        "div",
        { class: "row", style: "margin-top:10px" },
        h("button", { class: "btn primary", onclick: connect }, "Connect"),
      ),
      out,
    ),
    h(
      "div",
      { class: "row", style: "margin-top:12px" },
      h("button", { class: "btn", onclick: openView }, "Back"),
    ),
  );
}

async function runPull(address, code, shares, dry) {
  const bar = h("i"),
    status = h("div", { "aria-live": "polite" }, "Starting..."),
    cancel = h("button", { class: "btn" }, "Stop");
  show(
    h("h1", {}, dry ? "Practice run" : "Copying"),
    h(
      "p",
      { class: "muted" },
      "If this stops, run it again. Molt continues where it left off.",
    ),
    h(
      "div",
      { class: "card" },
      h("div", { class: "bar", role: "progressbar" }, bar),
      status,
      h("div", { class: "row" }, cancel),
    ),
  );
  try {
    const { id } = await api("POST", "/pull", {
      address,
      code,
      shares,
      dry_run: dry,
      bundle: state.bundle,
    });
    cancel.addEventListener("click", () =>
      api("POST", `/jobs/${id}/cancel`).catch(() => {}),
    );
    const end = await poll(id, (evs) => {
      for (const e of evs) {
        if (e.kind === "pull.started")
          status.textContent = `${e.share}: ${e.files} files, ${bytesText(e.bytes)}`;
        if (e.kind === "pull.progress") {
          status.textContent = `${e.share}: ${e.files_done} of ${e.files} files, ${bytesText(e.bytes_done)} of ${bytesText(e.bytes)}`;
          bar.style.width = `${e.bytes ? Math.min(100, Math.round((e.bytes_done / e.bytes) * 100)) : 100}%`;
        }
      }
    });
    if (end.status === "cancelled")
      return show(
        h("h1", {}, "Stopped"),
        h(
          "div",
          { class: "row" },
          h(
            "button",
            {
              class: "btn primary",
              onclick: () => runPull(address, code, shares, dry),
            },
            "Continue",
          ),
          h("button", { class: "btn", onclick: pullView }, "Back"),
        ),
      );
    if (end.status !== "done") throw new Error(end.error);
    const r = end.result;
    const got = r.results.find(
      (x) => x.share === "bundle" && !x.error && !(x.failures || []).length,
    );
    if (got && !dry) state.bundle = got.dest;
    const failed = r.results.flatMap((x) =>
      (x.failures || [])
        .map((f) => ({ share: x.share, ...f }))
        .concat(x.error ? [{ share: x.share, path: "", error: x.error }] : []),
    );
    show(
      h(
        "h1",
        {},
        dry
          ? "Practice run finished"
          : failed.length
            ? "Copied with problems"
            : "Copied",
      ),
      h(
        "div",
        { class: "card" },
        r.results.map((x) =>
          h(
            "div",
            {},
            h("strong", {}, x.share),
            " ",
            h(
              "span",
              { class: "muted" },
              x.error
                ? x.error
                : `${dry ? "would copy" : "copied"} ${x.fetched} files (${bytesText(x.bytes)}), ${x.skipped} already here`,
            ),
          ),
        ),
      ),
      failed.length > 0 &&
        h(
          "div",
          {},
          failed.map((f) =>
            h(
              "div",
              { class: "finding error" },
              h("h3", {}, f.path || f.share),
              h("div", { class: "mono" }, f.error),
            ),
          ),
          h(
            "button",
            {
              class: "btn primary",
              onclick: () => runPull(address, code, shares, dry),
            },
            "Try again",
          ),
        ),
      h(
        "div",
        { class: "row", style: "margin-top:12px" },
        h(
          "button",
          { class: "btn primary", onclick: openView },
          got && !dry
            ? "Continue: review the plan"
            : "Continue to open the bundle",
        ),
        h("button", { class: "btn", onclick: home }, "Start over"),
      ),
    );
  } catch (e) {
    show(
      h("h1", {}, "Could not copy"),
      h("div", { class: "note err" }, e.message),
      h(
        "div",
        { class: "row" },
        h("button", { class: "btn primary", onclick: pullView }, "Back"),
      ),
    );
  }
}

const STATUS = {
  pending: "Will be installed",
  satisfied: "Already here",
  manual: "Needs you",
};

async function reviewView() {
  steps(NEW, 1);
  show(
    h("h1", {}, "Review the plan"),
    h(
      "p",
      {},
      h("span", { class: "spin" }),
      " Comparing the bundle with this computer...",
    ),
  );
  let p;
  try {
    p = await api(
      "GET",
      "/plan" + q(state.bundle) + (state.exact ? "&exact=1" : ""),
    );
  } catch (e) {
    return openView(e.message);
  }
  state.plan = p;
  const label = (a) => {
    const it = p.items[a.item_id];
    return it
      ? `${it.name}${it.version ? " " + it.version : ""}`
      : a.description;
  };
  const section = (status, intro) => {
    const list = p.actions.filter((a) => a.status === status);
    if (!list.length) return null;
    return h(
      "details",
      { class: "group", open: status !== "satisfied" },
      h(
        "summary",
        {},
        STATUS[status],
        h("span", { class: "muted" }, `(${list.length})`),
      ),
      h(
        "div",
        { class: "items" },
        h("p", { class: "muted" }, intro),
        h(
          "ul",
          { class: "plain" },
          list.map((a) =>
            h(
              "li",
              {},
              h(
                "span",
                { class: "ico" },
                status === "satisfied" ? "✓" : status === "manual" ? "!" : "+",
              ),
              h(
                "span",
                {},
                a.description === label(a) ? a.description : label(a),
                a.reason && h("div", { class: "muted" }, a.reason),
              ),
            ),
          ),
        ),
      ),
    );
  };
  const pending = p.counts.pending || 0;
  show(
    h("h1", {}, "Review the plan"),
    h(
      "p",
      {},
      pending
        ? `${pending} steps will run on this computer. Nothing has changed yet.`
        : "There is nothing to install. This computer already matches the bundle.",
    ),
    pending > 0 &&
      h(
        "label",
        { class: "item" },
        h("input", {
          type: "checkbox",
          checked: state.exact,
          onchange: (e) => {
            state.exact = e.target.checked;
            reviewView();
          },
        }),
        h(
          "span",
          {},
          "Use the exact versions from the old computer",
          h(
            "div",
            { class: "muted" },
            "Off by default, so you get current, patched versions. Where a version is no longer offered, Molt installs the latest.",
          ),
        ),
      ),
    p.needs_admin &&
      !p.is_admin &&
      h(
        "div",
        { class: "note" },
        "Some steps need administrator rights. Windows will ask for permission, or you can restart Molt as administrator.",
      ),
    ...(p.warnings || []).map((w) => h("div", { class: "note" }, w)),
    section("pending", "Molt will do these, in this order."),
    section(
      "manual",
      "Molt cannot do these for you. You will see them again at the end.",
    ),
    section("satisfied", "Nothing to do for these."),
    h(
      "div",
      { class: "row", style: "margin-top:16px" },
      h("button", { class: "btn", onclick: openView }, "Back"),
      pending > 0 &&
        h(
          "button",
          { class: "btn", onclick: () => installView(true) },
          "Practice run",
        ),
      pending > 0 &&
        h(
          "button",
          { class: "btn primary", onclick: () => installView(false) },
          `Install ${pending} steps`,
        ),
    ),
  );
}

async function installView(dry) {
  steps(NEW, 2);
  const bar = h("i"),
    status = h("div", { "aria-live": "polite" }, "Starting..."),
    list = h("ul", { class: "plain" });
  const cancel = h("button", { class: "btn" }, "Stop");
  show(
    h("h1", {}, dry ? "Practice run" : "Installing"),
    h(
      "p",
      { class: "muted" },
      dry
        ? "Nothing is changed."
        : "Keep this window open. If something fails you can try again and Molt continues where it stopped.",
    ),
    h(
      "div",
      { class: "card" },
      h("div", { class: "bar", role: "progressbar" }, bar),
      status,
      list,
      h("div", { class: "row" }, cancel),
    ),
  );
  const rows = {};
  try {
    const { id } = await api("POST", "/apply", {
      bundle: state.bundle,
      dry_run: dry,
      exact: state.exact,
    });
    cancel.addEventListener("click", () =>
      api("POST", `/jobs/${id}/cancel`).catch(() => {}),
    );
    const end = await poll(id, (evs) => {
      for (const e of evs) {
        if (!e.action) continue;
        const key = e.action.id;
        if (e.kind === "action.started") {
          rows[key] = list.appendChild(
            h(
              "li",
              {},
              h("span", { class: "ico" }, "..."),
              h("span", {}, e.action.description),
            ),
          );
          status.textContent = `Step ${e.index} of ${e.total}: ${e.action.description}`;
        } else if (rows[key]) {
          const o = e.result.outcome;
          rows[key].firstChild.textContent =
            o === "failed" ? "✗" : o === "skipped" ? "↷" : "✓";
          if (o === "failed")
            rows[key].lastChild.append(
              h("div", { class: "note err mono" }, e.result.error),
            );
          bar.style.width = `${Math.round((e.index / e.total) * 100)}%`;
        }
      }
    });
    if (end.status === "cancelled")
      return show(
        h("h1", {}, "Stopped"),
        h("p", {}, "Run it again to continue where it stopped."),
        h(
          "div",
          { class: "row" },
          h(
            "button",
            { class: "btn primary", onclick: () => installView(dry) },
            "Continue",
          ),
          h("button", { class: "btn", onclick: reviewView }, "Back to plan"),
        ),
      );
    if (end.status !== "done") throw new Error(end.error);
    finishView(end.result, dry);
  } catch (e) {
    show(
      h("h1", {}, "Something stopped the install"),
      h("div", { class: "note err" }, e.message),
      h(
        "div",
        { class: "row" },
        h(
          "button",
          { class: "btn primary", onclick: () => installView(dry) },
          "Try again",
        ),
        h("button", { class: "btn", onclick: reviewView }, "Back to plan"),
      ),
    );
  }
}

async function finishView(r, dry) {
  const res = r.result;
  const failed = res.actions.filter((a) => a.outcome === "failed");
  let manual = [];
  try {
    manual = (
      await api(
        "GET",
        "/plan" + q(state.bundle) + (state.exact ? "&exact=1" : ""),
      )
    ).actions.filter((a) => a.status === "manual");
  } catch {
    /* the summary remains valid */
  }
  show(
    h(
      "h1",
      {},
      dry
        ? "Practice run finished"
        : failed.length
          ? "Finished with problems"
          : "All done",
    ),
    h(
      "div",
      { class: "card" },
      dry
        ? h(
            "span",
            { class: "chip info" },
            `${res.actions.length} steps would run, nothing was changed`,
          )
        : h("span", { class: "chip ok" }, `${res.done} done`),
      res.skipped > 0 &&
        h("span", { class: "chip info" }, `${res.skipped} already done`),
      failed.length > 0 &&
        h("span", { class: "chip error" }, `${failed.length} failed`),
    ),
    failed.length > 0 &&
      h(
        "div",
        {},
        h("h2", { style: "margin-top:16px" }, "What failed"),
        failed.map((f) =>
          h(
            "div",
            { class: "finding error" },
            h("h3", {}, f.description),
            h("div", { class: "mono" }, f.error),
          ),
        ),
        h(
          "button",
          { class: "btn primary", onclick: () => installView(false) },
          "Try again (continues where it stopped)",
        ),
      ),
    manual.length > 0 &&
      h(
        "div",
        {},
        h("h2", { style: "margin-top:16px" }, "Still for you to do"),
        h(
          "ul",
          { class: "plain" },
          manual.map((a) =>
            h(
              "li",
              {},
              h("span", { class: "ico" }, "!"),
              h(
                "span",
                {},
                a.description,
                a.reason && h("div", { class: "muted" }, a.reason),
              ),
            ),
          ),
        ),
      ),
    dry &&
      h(
        "div",
        { class: "row", style: "margin-top:12px" },
        h(
          "button",
          { class: "btn primary", onclick: () => installView(false) },
          "Install for real",
        ),
      ),
    h(
      "div",
      { class: "row", style: "margin-top:12px" },
      h("button", { class: "btn", onclick: home }, "Start over"),
    ),
  );
}

// Startup.
$("#pluginsBtn").addEventListener("click", () => {
  $("#pluginsList").replaceChildren(
    h(
      "ul",
      { class: "plain" },
      state.info.plugins.map((p) =>
        h(
          "li",
          {},
          h("strong", {}, p.name),
          h("span", { class: "muted" }, `${p.version} · ${p.source}`),
          h("span", {}, p.description),
        ),
      ),
    ),
  );
  $("#pluginsDlg").showModal();
});

(async function boot() {
  if (!token)
    return show(
      h("h1", {}, "Open Molt from the program"),
      h(
        "p",
        {},
        'Run "molt gui" and use the address it prints. The address carries a private key that lets this page talk to the program.',
      ),
    );
  try {
    state.info = await api("GET", "/info");
    $("#machine").replaceChildren(
      ...[
        state.info.hostname,
        `${state.info.os} ${state.info.arch}`,
        `v${state.info.version}`,
      ].map((t) => h("span", { class: "tag" }, t)),
    );
    $("#pluginsBtn").textContent = `${state.info.plugins.length} plugins`;
    home();
  } catch (e) {
    show(
      h("h1", {}, "Cannot reach Molt"),
      h("div", { class: "note err" }, e.message),
    );
  }
})();
