import { api, q } from "../core/api.js";
import { fill, h, note, plural, spinner, toast } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { pathBox } from "../core/widgets.js";

async function openView(message) {
  setStep("new", 0);
  state.bundle = state.bundle || state.info.default_bundle;
  const result = h("div");
  const picker = h("div");
  const input = pathBox(state.bundle, (v) => (state.bundle = v));
  let opened = false;

  const open = async () => {
    state.bundle = input.value.trim() || state.info.default_bundle;
    result.replaceChildren(spinner());
    try {
      const b = await api("GET", "/bundle" + q(state.bundle));
      if (!b.exists) {
        opened = false;
        return result.replaceChildren(note("err", "No molt.toml found in this folder."));
      }
      opened = true;
      const m = b.machine;
      const chosen = b.items.filter((i) => i.include).length;
      setStatus(`Bundle opened: ${plural(b.items.length, "item")}`);
      fill(
        result,
        note(
          "ok",
          `Scanned on ${m.hostname || "another computer"} (${m.os}, ${m.arch}): ${plural(b.items.length, "item")}, ${chosen} selected.`,
        ),
        m.os !== state.info.os &&
          note(
            "",
            `Created on ${m.os}; this computer runs ${state.info.os}. Compatible items are translated automatically; the rest are listed as manual steps.`,
          ),
      );
      drawActions();
    } catch (e) {
      opened = false;
      result.replaceChildren(note("err", e.message));
    }
  };

  const drawActions = () =>
    actions(
      h("button", { class: "btn", onclick: () => go("home") }, "Back"),
      h(
        "button",
        { class: "btn", onclick: () => go("pull") },
        "Receive from old computer",
      ),
      h("button", { class: "btn", onclick: open }, "Open"),
      opened &&
        h(
          "button",
          { class: "btn primary", onclick: () => go("review") },
          "Review the plan",
        ),
    );

  const browse = async (p) => {
    try {
      const d = await api("GET", "/fs" + (p ? q(p) : ""));
      const choose = (path) => {
        input.value = path;
        picker.replaceChildren();
        open();
      };
      picker.replaceChildren(
        h(
          "div",
          { class: "picker", role: "list" },
          d.parent &&
            h("button", { onclick: () => browse(d.parent) }, "↑ ", "Up one folder"),
          d.dirs.map((x) =>
            h(
              "button",
              { onclick: () => (x.bundle ? choose(x.path) : browse(x.path)) },
              "📁 ",
              x.name,
              x.bundle &&
                h("span", { class: "chip ok", style: "margin-left: auto" }, "bundle"),
            ),
          ),
          !d.dirs.length &&
            h("div", { class: "muted", style: "padding: 10px" }, "No folders here."),
        ),
        d.is_bundle &&
          h(
            "div",
            { class: "row mt" },
            h(
              "button",
              { class: "btn small", onclick: () => choose(d.path) },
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
    h("p", {}, "Select the bundle folder from your old computer."),
    message && note("err", message),
    h(
      "div",
      { class: "card" },
      h(
        "div",
        { class: "row" },
        input,
        h("button", { class: "btn", onclick: () => browse("") }, "Browse"),
      ),
      picker,
      result,
    ),
  );
  drawActions();
  const existing = await api("GET", "/bundle" + q(state.bundle)).catch(() => ({}));
  if (existing.exists) open();
}

route("open", openView);
