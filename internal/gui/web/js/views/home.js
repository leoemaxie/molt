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
      "Transfer your languages, tools, editor, and settings to a new computer. Passwords and private keys are never copied.",
    ),
    h(
      "div",
      { class: "grid" },
      h(
        "button",
        { class: "card choice", onclick: () => go("scan") },
        h("span", { class: "big" }, "Moving from this computer"),
        h(
          "span",
          { class: "muted" },
          "Scan your setup, run a health check, and save a bundle.",
        ),
      ),
      h(
        "button",
        { class: "card choice", onclick: () => go("open") },
        h("span", { class: "big" }, "Setting up this computer"),
        h(
          "span",
          { class: "muted" },
          "Open a bundle from your old computer and install what's in it.",
        ),
      ),
    ),
  );
}

route("home", home);
