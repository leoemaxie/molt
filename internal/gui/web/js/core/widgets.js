// Small pieces shared by several views.

import { h } from "./dom.js";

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
