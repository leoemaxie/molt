import { h } from "../core/dom.js";
import { go, route } from "../core/router.js";
import { setStep, show, setStatus } from "../core/shell.js";

function home() {
  setStep(null, -1);
  setStatus("Ready");
  show(
    h("h1", {}, "Move your developer setup"),
    h(
      "p",
      {},
      "Molt carries your languages, tools, editor and settings to a new computer, and points out what to fix on the way. Passwords and keys are never copied.",
    ),
    h(
      "div",
      { class: "grid" },
      h(
        "button",
        { class: "card choice", onclick: () => go("scan") },
        h("span", { class: "big" }, "I am moving out of this computer"),
        h(
          "span",
          { class: "muted" },
          "Scan this computer, check its health, and save a bundle to carry across.",
        ),
      ),
      h(
        "button",
        { class: "card choice", onclick: () => go("open") },
        h("span", { class: "big" }, "I am setting up this computer"),
        h(
          "span",
          { class: "muted" },
          "Open a bundle from your old computer and install everything in it.",
        ),
      ),
    ),
  );
}

route("home", home);
