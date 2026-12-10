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
      "div",
      { class: "card" },
      h("p", {}, "It is saved in this folder:"),
      h("code", { class: "mono" }, state.bundle),
      h(
        "div",
        { class: "row mt" },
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
    h("h2", {}, "On the new computer"),
    h(
      "ol",
      {},
      h(
        "li",
        {},
        'Copy the whole folder to a USB drive, or use "Share over Wi-Fi", which sends the bundle too.',
      ),
      h(
        "li",
        {},
        'Install Molt, then run the same app and choose "I am setting up this computer".',
      ),
      h("li", {}, "Open the folder and follow the steps."),
    ),
    h(
      "p",
      { class: "muted" },
      "The bundle holds settings and lists of what you have installed. It never holds passwords, tokens or private keys.",
    ),
    h(
      "p",
      { class: "muted" },
      "Sharing sends the bundle and package caches (npm, pip, Go and more) straight to the new computer, so nothing needs a USB drive and you do not download packages twice.",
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
          "Both computers must be on the same Wi-Fi or cable network. Molt shares only the folders listed in the bundle, read only, and only to a computer that has the code.",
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
      note("ok", "Sharing is on. Keep Molt open until the new computer has finished."),
      h(
        "div",
        { class: "card" },
        h(
          "div",
          { class: "muted" },
          'On the new computer, open Molt, choose "I am setting up this computer", then "Get downloads from my old computer", and type:',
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
          "Other addresses to try: " + st.addresses.slice(1).join(", "),
        ),
      h("h2", {}, "Being shared"),
      h(
        "ul",
        { class: "plain" },
        [
          { name: "Your Molt bundle", path: state.bundle, files: null },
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
