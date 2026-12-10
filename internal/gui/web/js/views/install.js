import { api, poll } from "../core/api.js";
import { h, plural } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, log, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { planUrl } from "./review.js";

async function installView(dry = false) {
  setStep("new", 2);
  const bar = h("i");
  const status = h("div", { "aria-live": "polite" }, "Starting…");
  const list = h("ul", { class: "plain" });
  const cancel = h("button", { class: "btn" }, "Stop");
  show(
    h("h1", {}, dry ? "Practice run" : "Installing"),
    h(
      "p",
      {},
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
    ),
  );
  actions(cancel);
  setStatus("Starting…", true);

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
    const end = await poll(id, (events) => {
      for (const e of events) {
        if (!e.action) continue;
        const key = e.action.id;
        if (e.kind === "action.started") {
          rows[key] = list.appendChild(
            h(
              "li",
              {},
              h("span", { class: "ico" }, "…"),
              h("span", {}, e.action.description),
            ),
          );
          status.textContent = `Step ${e.index} of ${e.total}: ${e.action.description}`;
          setStatus(status.textContent, true);
          log(`start  ${e.action.description}`);
        } else if (rows[key]) {
          const outcome = e.result.outcome;
          const ico = rows[key].firstChild;
          ico.textContent =
            outcome === "failed" ? "✗" : outcome === "skipped" ? "↷" : "✓";
          ico.className =
            "ico " + (outcome === "failed" ? "err" : outcome === "done" ? "ok" : "");
          if (outcome === "failed") {
            rows[key].append(
              h(
                "details",
                { class: "more", open: true },
                h("summary", {}, "Error"),
                h("pre", {}, e.result.error),
              ),
            );
          }
          bar.style.width = `${Math.round((e.index / e.total) * 100)}%`;
          log(
            `${outcome}  ${e.action.description}${e.result.error ? "\n" + e.result.error : ""}`,
          );
        }
      }
    });
    if (end.status === "cancelled") {
      setStatus("Stopped");
      show(
        h("h1", {}, "Stopped"),
        h("p", {}, "Run it again to continue where it stopped."),
      );
      return actions(
        h("button", { class: "btn", onclick: () => go("review") }, "Back to plan"),
        h(
          "button",
          { class: "btn primary", onclick: () => installView(dry) },
          "Continue",
        ),
      );
    }
    if (end.status !== "done") throw new Error(end.error);
    finishView(end.result, dry);
  } catch (e) {
    setStatus("Install stopped");
    show(
      h("h1", {}, "Something stopped the install"),
      h("div", { class: "note err" }, e.message),
    );
    actions(
      h("button", { class: "btn", onclick: () => go("review") }, "Back to plan"),
      h("button", { class: "btn primary", onclick: () => installView(dry) }, "Try again"),
    );
  }
}

async function finishView(r, dry) {
  const res = r.result;
  const failed = res.actions.filter((a) => a.outcome === "failed");
  let manual = [];
  try {
    manual = (await api("GET", planUrl())).actions.filter((a) => a.status === "manual");
  } catch {
    /* the summary remains valid */
  }
  setStatus(
    dry
      ? "Practice run finished"
      : failed.length
        ? `Finished: ${plural(failed.length, "step")} failed`
        : "All done",
  );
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
      res.skipped > 0 && h("span", { class: "chip info" }, `${res.skipped} already done`),
      failed.length > 0 && h("span", { class: "chip error" }, `${failed.length} failed`),
    ),
    failed.length > 0 && [
      h("h2", {}, "What failed"),
      failed.map((f) =>
        h(
          "div",
          { class: "finding" },
          h("span", { class: "badge error" }, "Failed"),
          h("h3", {}, f.description),
          h("div", { class: "mono" }, f.error),
        ),
      ),
    ],
    manual.length > 0 && [
      h("h2", {}, "Still for you to do"),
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
    ],
  );
  actions(
    h("button", { class: "btn", onclick: () => go("home") }, "Start over"),
    failed.length > 0 &&
      h(
        "button",
        { class: "btn primary", onclick: () => installView(false) },
        "Try again (continues where it stopped)",
      ),
    dry &&
      h(
        "button",
        { class: "btn primary", onclick: () => installView(false) },
        "Install for real",
      ),
  );
}

route("install", installView);
