// Small pieces shared by several views.

import { api, q } from "./api.js";
import { h, toast } from "./dom.js";

/** A text input for a folder path. */
export function pathBox(value, onChange) {
  const input = h("input", {
    type: "text",
    class: "mono",
    value,
    "aria-label": "Bundle folder",
    spellcheck: "false",
  });
  input.addEventListener("change", () => onChange(input.value.trim()));
  return input;
}

function joinSavePath(dir, currentVal) {
  const sep = dir.includes("\\") ? "\\" : "/";
  const cleaned = String(currentVal || "").trim();
  const parts = cleaned ? cleaned.split(/[\\/]+/).filter(Boolean) : [];
  const last = parts.length ? parts[parts.length - 1] : "";
  const name = last && !last.endsWith(":") ? last : "molt-bundle";
  const base = dir.length > 1 && dir.endsWith(sep) ? dir.slice(0, -1) : dir;
  return base.endsWith(sep) ? `${base}${name}` : `${base}${sep}${name}`;
}

/**
 * Reusable folder picker backed by GET /api/fs.
 * In saveMode, selecting a directory preserves the target bundle folder name
 * from getInitialPath() (defaulting to "molt-bundle").
 */
export function folderPicker({ getInitialPath, onSelect, saveMode = false }) {
  const el = h("div");
  let isOpen = false;
  let current = "";
  let parent = "";

  const close = () => {
    isOpen = false;
    el.replaceChildren();
  };

  const load = async (target) => {
    try {
      const url = target ? `/fs${q(target)}&resolve=1` : "/fs?resolve=1";
      const d = await api("GET", url);
      current = d.path;
      parent = d.parent || "";

      const pathInput = h("input", {
        type: "text",
        class: "mono",
        value: d.path,
        "aria-label": "Current folder",
        spellcheck: "false",
      });
      const goToPath = () => load(pathInput.value.trim());
      pathInput.addEventListener("keydown", (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          goToPath();
        }
      });

      const choose = (path) => {
        close();
        onSelect(saveMode ? joinSavePath(path, getInitialPath()) : path);
      };

      const canSelect = saveMode || d.is_bundle;
      el.replaceChildren(
        h(
          "div",
          { class: "picker-wrap" },
          h(
            "div",
            { class: "picker-bar" },
            h(
              "button",
              {
                type: "button",
                class: "btn small",
                disabled: !parent,
                onclick: () => load(parent),
              },
              "↑ Up",
            ),
            pathInput,
            h("button", { type: "button", class: "btn small", onclick: goToPath }, "Go"),
          ),
          h(
            "div",
            { class: "picker", role: "list" },
            d.dirs.map((x) =>
              h(
                "button",
                {
                  type: "button",
                  onclick: () => (!saveMode && x.bundle ? choose(x.path) : load(x.path)),
                },
                "📁 ",
                x.name,
                x.bundle &&
                  h("span", { class: "chip ok", style: "margin-left: auto" }, "bundle"),
              ),
            ),
            !d.dirs.length &&
              h("div", { class: "muted", style: "padding: 10px" }, "No folders here."),
          ),
          h(
            "div",
            { class: "picker-foot" },
            h("button", { type: "button", class: "btn small", onclick: close }, "Cancel"),
            canSelect &&
              h(
                "button",
                {
                  type: "button",
                  class: "btn small primary",
                  onclick: () => choose(current),
                },
                "Use this folder",
              ),
          ),
        ),
      );
    } catch (e) {
      toast(e.message);
    }
  };

  const toggle = () => {
    if (isOpen) {
      close();
    } else {
      isOpen = true;
      load(getInitialPath());
    }
  };

  return { el, toggle, close };
}

/**
 * A row of filter chips. options is [{ key, label, count }]; onSelect gets the
 * chosen key, or null for "All".
 */
export function filterChips(options, active, onSelect) {
  const wrap = h("div", { class: "filters", role: "group", "aria-label": "Filter" });
  const draw = (current) => {
    const all = options.reduce((n, o) => n + o.count, 0);
    wrap.replaceChildren(
      ...[{ key: null, label: "All", count: all }, ...options].map((o) =>
        h(
          "button",
          {
            type: "button",
            "aria-pressed": String(o.key === current),
            onclick: () => {
              draw(o.key);
              onSelect(o.key);
            },
          },
          o.label,
          h("span", { class: "count" }, o.count),
        ),
      ),
    );
  };
  draw(active);
  return wrap;
}

/** A labelled field. */
export const field = (label, control) =>
  h("label", { class: "field" }, h("span", { class: "muted" }, label), control);
