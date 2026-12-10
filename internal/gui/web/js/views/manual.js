import { api, q } from "../core/api.js";
import { h, plural, toast } from "../core/dom.js";
import { state } from "../core/state.js";

/**
 * The steps only the person can do, as a checklist. It reads and writes the same
 * list as `molt verify` and `molt done`, so a step ticked here shows as done on the
 * command line too. Molt marks a step done itself when it can see that it is (a key
 * now in place, a tool now on PATH); anything else waits for the person's tick.
 */
export function manualChecklist({ readonly = false } = {}) {
  const root = h("section", { class: "todo", hidden: true });
  let busy = false;

  const post = async (path, body) => {
    if (busy) return;
    busy = true;
    root.setAttribute("aria-busy", "true");
    try {
      draw(await api("POST", path, { bundle: state.bundle, ...body }));
      return true;
    } catch (e) {
      toast(e.message);
      // Put the boxes back as they really are.
      load();
    } finally {
      busy = false;
      root.removeAttribute("aria-busy");
    }
  };

  const checkAgain = async () => {
    const before = root.dataset.done || "0";
    if (await post("/manual/verify")) {
      const found = Number(root.dataset.done) - Number(before);
      toast(found > 0 ? `Found ${plural(found, "step")} done` : "Nothing new found");
    }
  };

  const row = (s) => {
    const done = s.state === "done";
    if (readonly) {
      return h(
        "li",
        {},
        h("span", { class: "ico" }, done ? "✓" : "!"),
        h("span", {}, s.task, s.why && h("div", { class: "muted" }, s.why)),
      );
    }
    const box = h("input", {
      type: "checkbox",
      checked: done,
      // Molt saw this one for itself; there is nothing for the person to take back.
      disabled: done && s.via === "verified",
      onchange: () => post("/manual/done", { ids: [s.id], undo: !box.checked }),
    });
    return h(
      "li",
      { class: done ? "done" : "" },
      h(
        "label",
        {},
        box,
        h(
          "span",
          {},
          h("span", { class: "task" }, s.task),
          done &&
            h(
              "span",
              { class: "chip ok" },
              s.via === "verified" ? "Molt found it done" : "marked by you",
            ),
          s.why && h("div", { class: "muted" }, s.why),
        ),
      ),
    );
  };

  function draw(st) {
    root.dataset.done = String(st.done);
    root.hidden = st.steps.length === 0;
    root.replaceChildren(
      h(
        "div",
        { class: "todo-head" },
        h("h2", {}, st.open > 0 ? "Still for you to do" : "For you to do"),
        h(
          "span",
          { class: "muted", "aria-live": "polite" },
          st.open > 0
            ? `${st.open} open · ${st.done} done`
            : `All ${plural(st.done, "step")} done`,
        ),
        !readonly &&
          h("button", { class: "btn small", onclick: checkAgain }, "Check again"),
      ),
      readonly
        ? h("p", { class: "muted" }, "These are for you once the real install has run.")
        : st.open === 0
          ? h("div", { class: "note ok" }, "Nothing left for you.")
          : h(
              "p",
              { class: "muted" },
              "Tick a step when you have done it. “Check again” lets Molt look for itself.",
            ),
      h("ul", { class: "plain" }, st.steps.map(row)),
    );
  }

  async function load() {
    try {
      draw(await api("GET", "/manual" + q(state.bundle)));
    } catch {
      /* the summary above stays valid without the list */
    }
  }

  load();

  return root;
}
