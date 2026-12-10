// Talks to the Go engine. All logic lives there; the page only draws screens.

import { $ } from "./dom.js";

// The token comes from the URL fragment (browser) or from the page itself
// (native window).
export const token =
  decodeURIComponent(location.hash.slice(1)) || $("meta[name=molt-token]")?.content || "";

// Keep the token out of the address bar.
history.replaceState(null, "", location.pathname);

export async function api(method, path, body) {
  const hasBody = body || method !== "GET";
  const res = await fetch("/api" + path, {
    method,
    headers: {
      "X-Molt-Token": token,
      ...(hasBody ? { "Content-Type": "application/json" } : {}),
    },
    body: body ? JSON.stringify(body) : method !== "GET" ? "{}" : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

export const q = (path) => "?path=" + encodeURIComponent(path);

/** Follow a background job until it stops; onEvents gets each batch of events. */
export async function poll(id, onEvents) {
  let since = 0;
  for (;;) {
    const s = await api("GET", `/jobs/${id}?since=${since}`);
    since = s.next;
    if (s.events && s.events.length) onEvents(s.events);
    if (s.status !== "running") return s;
    await new Promise((r) => setTimeout(r, 400));
  }
}
