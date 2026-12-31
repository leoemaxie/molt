import { api } from "../core/api.js";
import { bytesText, fill, h, note, toast } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { actions, log, setStatus, setStep, show } from "../core/shell.js";
import { state } from "../core/state.js";

function doneView() {
  setStep("old", 3);
  setStatus("Bundle ready");
  show(
    h("h1", {}, "Your bundle is ready"),
    h(
      "p",
      {},
      "Your setup is saved to the folder below. Move it to your new computer to restore.",
    ),
    h(
      "div",
      { class: "card" },
      h("div", { class: "muted" }, "Bundle folder"),
      h(
        "div",
        { class: "row spread" },
        h("code", { class: "mono" }, state.bundle),
        h(
          "button",
          {
            class: "btn small",
            onclick: () =>
              navigator.clipboard
                ?.writeText(state.bundle)
                .then(() => toast("Path copied")),
          },
          "Copy path",
        ),
      ),
    ),
    h("h2", {}, "Move to your new computer"),
    h(
      "div",
      { class: "grid" },
      h(
        "div",
        { class: "card option" },
        h("h3", {}, "Over Wi-Fi"),
        h(
          "p",
          { class: "muted" },
          "Best on the same network. Transfers the bundle and cached packages directly.",
        ),
      ),
      h(
        "div",
        { class: "card option" },
        h("h3", {}, "USB drive or cloud folder"),
        h(
          "p",
          { class: "muted" },
          "Copy the bundle folder manually. Packages are downloaded on the new computer.",
        ),
      ),
    ),
    h("h2", {}, "On the new computer"),
    h(
      "ol",
      { class: "steps-list" },
      h("li", {}, "Install Molt and open it."),
      h("li", {}, 'Choose "Setting up this computer".'),
      h("li", {}, "Open the bundle, review the plan, and install."),
    ),
    h(
      "p",
      { class: "muted mt" },
      "Passwords, tokens, and private keys are never included.",
    ),
  );
  actions(
    h("button", { class: "btn", onclick: () => go("home") }, "Start over"),
    h("button", { class: "btn", onclick: () => go("choose") }, "Back"),
    h("button", { class: "btn primary", onclick: () => go("share") }, "Share over Wi-Fi"),
  );
}
async function shareView() {
  setStep("old", 3);
  const box = h("div");
  show(h("h1", {}, "Share over Wi-Fi"), box);

  const render = (st) => {
    if (!st.running) {
      setStatus("Not sharing");
      box.replaceChildren(
        h(
          "p",
          {},
          "Both computers must be on the same network. Shares are read-only and require the pairing code.",
        ),
      );
      actions(
        h("button", { class: "btn", onclick: doneView }, "Back"),
        h("button", { class: "btn primary", onclick: start }, "Start sharing"),
      );
      return;
    }
    setStatus(`Sharing on port ${st.port}`, true);
    const addr = st.addresses?.[0] || "this-computer:" + st.port;
    fill(
      box,
      note("ok", "Sharing active. Keep Molt open until the transfer finishes."),
      h(
        "div",
        { class: "card" },
        h(
          "div",
          { class: "muted" },
          'On the new computer, choose "Setting up this computer" → "Receive from old computer" and enter:',
        ),
        h(
          "div",
          { class: "mt" },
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
          "Other addresses: " + st.addresses.slice(1).join(", "),
        ),
      h("h2", {}, "Shared folders"),
      h(
        "ul",
        { class: "plain" },
        [
          { name: "Molt bundle", path: state.bundle, files: null },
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
                { class: "muted mono" },
                x.files == null
                  ? x.path
                  : `${x.path} · ${x.files} files · ${bytesText(x.bytes)}`,
              ),
            ),
          ),
        ),
      ),
    );
    actions(
      h("button", { class: "btn", onclick: doneView }, "Back"),
      h("button", { class: "btn primary", onclick: stop }, "Stop sharing"),
    );
  };

  const call = async (path, body) => {
    try {
      const st = await api("POST", path, body);
      log(path === "/share/stop" ? "sharing stopped" : "sharing started");
      render(st);
    } catch (e) {
      toast(e.message);
    }
  };
  const start = () => call("/share/start", { bundle: state.bundle });
  const stop = () => call("/share/stop");

  try {
    render(await api("GET", "/share"));
  } catch (e) {
    box.replaceChildren(note("err", e.message));
  }
}

route("done", doneView);
route("share", shareView);
