import { api, poll } from "../core/api.js";
import { bytesText, h, note, spinner } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, log, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";
import { field } from "../core/widgets.js";

function pullView() {
  setStep("new", 0);
  setStatus("Ready");
  const addr = h("input", {
    type: "text",
    class: "mono",
    placeholder: "192.168.1.20:5050",
    "aria-label": "Address",
    spellcheck: "false",
  });
  const code = h("input", {
    type: "text",
    class: "mono",
    placeholder: "XXXX-XXXX-XXXX-XXXX-XXXX-XXXX",
    "aria-label": "Code",
    spellcheck: "false",
    autocomplete: "off",
  });
  const out = h("div");
  const found = h("div");

  const find = async () => {
    found.replaceChildren(spinner(), " Looking on this networkâ€¦");
    try {
      const { found: list } = await api("POST", "/pull/find");
      if (!list.length) {
        return found.replaceChildren(
          note(
            "",
            'No computer found. On the old computer choose "Share over Wi-Fi", check that both are on the same Wi-Fi, and allow Molt through the firewall if Windows asks. You can also type the address it shows.',
          ),
        );
      }
      if (list.length === 1) {
        addr.value = list[0].address;
        return found.replaceChildren(
          note("ok", `Found ${list[0].name}. Now type the code it shows.`),
        );
      }
      found.replaceChildren(
        h("div", {}, "More than one computer is sharing. Pick yours:"),
        h(
          "div",
          { class: "row mt" },
          list.map((f) =>
            h(
              "button",
              {
                class: "btn",
                onclick: () => {
                  addr.value = f.address;
                  found.replaceChildren(
                    note("ok", `Chose ${f.name}. Now type the code it shows.`),
                  );
                },
              },
              f.name,
            ),
          ),
        ),
      );
    } catch (e) {
      found.replaceChildren(note("err", e.message));
    }
  };

  const connect = async () => {
    out.replaceChildren(spinner(), " Connectingâ€¦");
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
            h("span", { class: "v" }, `${x.files} files Â· ${bytesText(x.bytes)}`),
            h("div", { class: "muted" }, x.error || `goes to ${x.dest}`),
          ),
        );
      });
      const begin = (dry) =>
        runPull(
          addr.value.trim(),
          code.value.trim(),
          [...checks].filter(([, c]) => c.checked).map(([n]) => n),
          dry,
        );
      out.replaceChildren(
        note("ok", `Connected to ${l.name}.`),
        h("div", { class: "items" }, rows),
      );
      actions(
        h("button", { class: "btn", onclick: () => go("open") }, "Back"),
        h("button", { class: "btn", onclick: () => begin(true) }, "Practice run"),
        h(
          "button",
          { class: "btn primary", onclick: () => begin(false) },
          "Copy to this computer",
        ),
      );
    } catch (e) {
      out.replaceChildren(note("err", e.message));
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
      h("div", { class: "mt" }),
      field("Address", addr),
      field("Code", code),
      h("button", { class: "btn primary", onclick: connect }, "Connect"),
      out,
    ),
  );
  actions(h("button", { class: "btn", onclick: () => go("open") }, "Back"));
}

async function runPull(address, code, shares, dry) {
  const bar = h("i");
  const status = h("div", { "aria-live": "polite" }, "Startingâ€¦");
  const cancel = h("button", { class: "btn" }, "Stop");
  show(
    h("h1", {}, dry ? "Practice run" : "Copying"),
    h("p", {}, "If this stops, run it again. Molt continues where it left off."),
    h(
      "div",
      { class: "card" },
      h("div", { class: "bar", role: "progressbar" }, bar),
      status,
    ),
  );
  actions(cancel);
  setStatus(dry ? "Practice runâ€¦" : "Copyingâ€¦", true);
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
    const end = await poll(id, (events) => {
      for (const e of events) {
        if (e.kind === "pull.started") {
          status.textContent = `${e.share}: ${e.files} files, ${bytesText(e.bytes)}`;
          log(status.textContent);
        }
        if (e.kind === "pull.progress") {
          status.textContent = `${e.share}: ${e.files_done} of ${e.files} files, ${bytesText(e.bytes_done)} of ${bytesText(e.bytes)}`;
          bar.style.width = `${e.bytes ? Math.min(100, Math.round((e.bytes_done / e.bytes) * 100)) : 100}%`;
          setStatus(status.textContent, true);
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
        h("button", { class: "btn", onclick: pullView }, "Back"),
        h(
          "button",
          { class: "btn primary", onclick: () => runPull(address, code, shares, dry) },
          "Continue",
        ),
      );
    }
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
    setStatus(failed.length ? "Copied with problems" : "Copied");
    show(
      h(
        "h1",
        {},
        dry ? "Practice run finished" : failed.length ? "Copied with problems" : "Copied",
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
      failed.map((f) =>
        h(
          "div",
          { class: "finding" },
          h("span", { class: "badge error" }, "Failed"),
          h("h3", {}, f.path || f.share),
          h("div", { class: "mono" }, f.error),
        ),
      ),
    );
    actions(
      h("button", { class: "btn", onclick: () => go("home") }, "Start over"),
      failed.length > 0 &&
        h(
          "button",
          { class: "btn", onclick: () => runPull(address, code, shares, dry) },
          "Try again",
        ),
      h(
        "button",
        { class: "btn primary", onclick: () => go("open") },
        got && !dry ? "Continue: review the plan" : "Continue to open the bundle",
      ),
    );
  } catch (e) {
    setStatus("Copy failed");
    show(h("h1", {}, "Could not copy"), note("err", e.message));
    actions(h("button", { class: "btn primary", onclick: pullView }, "Back"));
  }
}

route("pull", pullView);
