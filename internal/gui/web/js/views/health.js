import { api, q } from "../core/api.js";
import { h, note, plural, spinner } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { filterChips } from "../core/widgets.js";

const SEVERITY = { error: 3, warning: 2, info: 1 };
const LABEL = { error: "Needs action", warning: "Worth a look", info: "Info" };

async function healthView() {
  setStep("old", 1);
  setStatus("Checking health…", true);
  show(
    h("h1", {}, "Health check"),
    h("p", {}, spinner(), " Looking for things to fix before you leave…"),
  );
  try {
    const { report, live } = await api("GET", "/doctor" + q(state.bundle));
    const findings = report.findings.toSorted(
      (a, b) => SEVERITY[b.severity] - SEVERITY[a.severity],
    );
    const list = h("div");
    const draw = (severity) => {
      const shown = severity ? findings.filter((f) => f.severity === severity) : findings;
      list.replaceChildren(...shown.map(findingRow));
    };
    draw(null);
    setStatus(
      findings.length
        ? `Health check: ${plural(findings.length, "finding")}`
        : "Health check: nothing to fix",
    );
    show(
      h("h1", {}, "Health check"),
      h(
        "p",
        {},
        findings.length
          ? "Fix what you can before wiping this computer. Work that exists only here matters most."
          : "Nothing needs fixing. This computer looks healthy.",
      ),
      findings.length > 0 &&
        filterChips(
          ["error", "warning", "info"]
            .filter((k) => report.counts[k])
            .map((k) => ({ key: k, label: LABEL[k], count: report.counts[k] })),
          null,
          draw,
        ),
      list,
      !live &&
        note(
          "",
          "This bundle was scanned on another computer, so checks that need the live machine were skipped.",
        ),
      ...(report.warnings || []).map((w) => note("", w)),
    );
    actions(
      h("button", { class: "btn", onclick: healthView }, "Check again"),
      h("button", { class: "btn primary", onclick: () => go("choose") }, "Continue"),
    );
  } catch (e) {
    setStatus("Health check failed");
    show(note("err", e.message));
    actions(h("button", { class: "btn", onclick: () => go("scan") }, "Back"));
  }
}

function findingRow(f) {
  return h(
    "div",
    { class: "finding" },
    h("span", { class: "badge " + f.severity }, LABEL[f.severity]),
    h("h3", {}, f.title),
    f.detail && h("div", {}, f.detail),
    f.location && h("div", { class: "mono muted" }, f.location),
    f.fix && h("div", { class: "fix" }, "What to do: ", f.fix),
  );
}

route("health", healthView);
