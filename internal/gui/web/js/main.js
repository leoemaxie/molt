// Molt GUI entry point. All logic lives in the Go engine; the page only draws
// screens and calls /api.

import { api, token } from "./core/api.js";
import { $, h, note } from "./core/dom.js";
import { go } from "./core/router.js";
import { setStatus, show } from "./core/shell.js";
import { state } from "./core/state.js";

import "./views/home.js";
import "./views/scan.js";
import "./views/health.js";
import "./views/choose.js";
import "./views/done.js";
import "./views/open.js";
import "./views/pull.js";
import "./views/review.js";
import "./views/install.js";

async function boot() {
  if (!token) {
    return show(
      h(
        "div",
        { class: "empty-state" },
        h("h1", {}, "Open Molt from the terminal"),
        h("p", {}, "Start Molt from the terminal and open the URL it prints."),
        h("div", { class: "cmd" }, "molt gui"),
        h(
          "p",
          { class: "muted" },
          "The URL includes a session token to block unauthorized access.",
        ),
      ),
    );
  }
  try {
    state.info = await api("GET", "/info");
    const version = String(state.info.version).replace(/^v/, "");
    $("#machine").replaceChildren(
      ...[state.info.hostname, `${state.info.os} ${state.info.arch}`, `v${version}`].map(
        (t) => h("span", { class: "tag" }, t),
      ),
    );
    $("#pluginsBtn").replaceChildren(
      h("span", {}, "Plugins"),
      h("span", { class: "muted" }, state.info.plugins.length),
    );
    go("home");
  } catch (e) {
    setStatus("Cannot reach Molt");
    show(h("h1", {}, "Cannot reach Molt"), note("err", e.message));
  }
}

boot();
