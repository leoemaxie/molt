import { api, q } from "../core/api.js";
import { h, note, spinner } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, fit, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { filterChips } from "../core/widgets.js";

const STATUS = {
  pending: { label: "Will be installed", icon: "+", badge: "info" },
  manual: { label: "Needs you", icon: "!", badge: "warning" },
  satisfied: { label: "Already here", icon: "✓", badge: "ok" },
};

export const planUrl = () => "/plan" + q(state.bundle) + (state.exact ? "&exact=1" : "");

async function reviewView() {
  setStep("new", 1);
  setStatus("Comparing bundle with this computer…", true);
  show(
    h("h1", {}, "Review the plan"),
    h("p", {}, spinner(), " Comparing bundle with this computer…"),
  );
  let plan;
  try {
    plan = await api("GET", planUrl());
  } catch (e) {
    return go("open", e.message);
  }
  state.plan = plan;
  const pending = plan.counts.pending || 0;
  setStatus(`${pending} steps to run`);

  const label = (a) => {
    const it = plan.items[a.item_id];
    return it ? `${it.name}${it.version ? " " + it.version : ""}` : a.description;
  };

  const body = h("tbody");
  const draw = (status) => {
    const rows = plan.actions.filter((a) => !status || a.status === status);
    body.replaceChildren(
      ...(rows.length
        ? rows.map((a) =>
            h(
              "tr",
              {},
              h(
                "td",
                {},
                h(
                  "span",
                  { class: "badge " + STATUS[a.status].badge },
                  STATUS[a.status].label,
                ),
              ),
              h("td", {}, a.description === label(a) ? a.description : label(a)),
              h("td", { class: "muted" }, a.reason || ""),
            ),
          )
        : [h("tr", {}, h("td", { class: "empty", colspan: 3 }, "Nothing here."))]),
    );
  };
  draw(null);

  show(
    h("h1", {}, "Review the plan"),
    h(
      "p",
      {},
      pending
        ? `${pending} steps pending. Nothing has changed yet.`
        : "Nothing to install. This computer matches the bundle.",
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
          "Pin exact versions from old computer",
          h(
            "div",
            { class: "muted" },
            "Off by default to install current versions. Falls back to latest if a pinned version is unavailable.",
          ),
        ),
      ),
    plan.needs_admin &&
      !plan.is_admin &&
      note(
        "",
        "Some steps require administrator privileges. You may be prompted for permission.",
      ),
    ...(plan.warnings || []).map((w) => note("", w)),
    filterChips(
      Object.keys(STATUS)
        .filter((k) => plan.counts[k])
        .map((k) => ({ key: k, label: STATUS[k].label, count: plan.counts[k] })),
      null,
      draw,
    ),
    h(
      "div",
      { class: "table-wrap" },
      h(
        "table",
        { class: "tbl" },
        h(
          "thead",
          {},
          h("tr", {}, h("th", {}, "Status"), h("th", {}, "Step"), h("th", {}, "Detail")),
        ),
        body,
      ),
    ),
  );
  fit();
  actions(
    h("button", { class: "btn", onclick: () => go("open") }, "Back"),
    pending > 0 &&
      h("button", { class: "btn", onclick: () => go("install", true) }, "Dry run"),
    pending > 0 &&
      h(
        "button",
        { class: "btn primary", onclick: () => go("install", false) },
        `Install ${pending} steps`,
      ),
  );
}

route("review", reviewView);
