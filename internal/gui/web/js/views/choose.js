import { api, q } from "../core/api.js";
import { h, toast } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, fit, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { filterChips } from "../core/widgets.js";

const COLUMNS = [
  ["name", "Name"],
  ["kind", "Kind"],
  ["version", "Version"],
  ["plugin", "Plugin"],
];

async function chooseView() {
  setStep("old", 2);
  let bundle;
  try {
    bundle = await api("GET", "/bundle" + q(state.bundle));
  } catch (e) {
    return toast(e.message);
  }
  const items = bundle.items;
  const included = Object.fromEntries(items.map((i) => [i.id, i.include]));
  const view = { plugin: null, text: "", key: "name", dir: 1 };

  const counter = h("strong");
  const updateCount = () => {
    const n = Object.values(included).filter(Boolean).length;
    counter.textContent = `${n} of ${items.length} selected`;
    setStatus(`${n} of ${items.length} items selected`);
  };

  // Save selection changes in one request after a short pause.
  let pending = {};
  let timer;
  const save = (ids, value) => {
    for (const id of ids) {
      included[id] = value;
      pending[id] = value;
    }
    updateCount();
    clearTimeout(timer);
    timer = setTimeout(async () => {
      const batch = pending;
      pending = {};
      try {
        await api("PUT", "/bundle/selection" + q(state.bundle), { include: batch });
      } catch (e) {
        toast("Could not save: " + e.message);
      }
    }, 300);
  };

  const visible = () => {
    const t = view.text.toLowerCase();
    return items
      .filter((i) => !view.plugin || i.plugin === view.plugin)
      .filter((i) => !t || `${i.name} ${i.kind} ${i.plugin}`.toLowerCase().includes(t))
      .toSorted(
        (a, b) =>
          view.dir * String(a[view.key] ?? "").localeCompare(String(b[view.key] ?? "")),
      );
  };

  const master = h("input", { type: "checkbox", "aria-label": "Select all shown" });
  const head = h("tr", {}, h("th", { class: "check" }, master));
  const body = h("tbody");

  const drawHead = () => {
    head.replaceChildren(
      h("th", { class: "check" }, master),
      ...COLUMNS.map(([key, label]) =>
        h(
          "th",
          {
            class: "sort",
            "aria-sort":
              view.key === key ? (view.dir > 0 ? "ascending" : "descending") : "none",
            onclick: () => {
              view.dir = view.key === key ? -view.dir : 1;
              view.key = key;
              draw();
            },
          },
          label,
          view.key === key ? (view.dir > 0 ? " ↑" : " ↓") : "",
        ),
      ),
    );
  };

  const draw = () => {
    const rows = visible();
    drawHead();
    body.replaceChildren(
      ...(rows.length
        ? rows.map(row)
        : [h("tr", {}, h("td", { class: "empty", colspan: 5 }, "Nothing matches."))]),
    );
    const n = rows.filter((i) => included[i.id]).length;
    master.checked = rows.length > 0 && n === rows.length;
    master.indeterminate = n > 0 && n < rows.length;
  };

  const row = (it) => {
    const cb = h("input", {
      type: "checkbox",
      checked: included[it.id],
      "aria-label": `Include ${it.name}`,
    });
    cb.addEventListener("change", () => {
      save([it.id], cb.checked);
      draw();
    });
    return h(
      "tr",
      {},
      h("td", { class: "check" }, cb),
      h("td", {}, it.name, it.note && h("div", { class: "muted" }, it.note)),
      h("td", { class: "num" }, it.kind),
      h("td", { class: "num" }, it.version || ""),
      h("td", { class: "num" }, it.plugin),
    );
  };

  master.addEventListener("change", () => {
    save(
      visible().map((i) => i.id),
      master.checked,
    );
    draw();
  });

  const counts = {};
  for (const it of items) counts[it.plugin] = (counts[it.plugin] || 0) + 1;

  const search = h("input", {
    type: "search",
    placeholder: "Search items",
    "aria-label": "Search items",
  });
  search.addEventListener("input", () => {
    view.text = search.value.trim();
    draw();
  });

  updateCount();
  draw();
  show(
    h("h1", {}, "Choose what to take"),
    h(
      "p",
      {},
      "Untick anything you do not want on the new computer. Your choice is saved as you go.",
    ),
    h("div", { class: "row spread", style: "margin-bottom: 12px" }, search, counter),
    filterChips(
      Object.keys(counts)
        .toSorted()
        .map((plugin) => ({ key: plugin, label: plugin, count: counts[plugin] })),
      null,
      (plugin) => {
        view.plugin = plugin;
        draw();
      },
    ),
    h(
      "div",
      { class: "table-wrap" },
      h("table", { class: "tbl" }, h("thead", {}, head), body),
    ),
  );
  fit();
  actions(
    h("button", { class: "btn", onclick: () => go("health") }, "Back"),
    h("button", { class: "btn primary", onclick: () => go("done") }, "Finish"),
  );
}

route("choose", chooseView);
