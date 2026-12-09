// Parts of the property inspector that every action's page shows: pairing
// with the Host, the last refusal, and pick lists filled from the Host.
// Text from the Host only ever goes in through textContent or value.
import type { Choices, PairingView } from "../inspector-protocol";
import type { Inspector } from "./connection";

type Child = Node | string | null | false;

/** Makes an element with properties and children. */
export function h<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  props: Partial<HTMLElementTagNameMap[K]> = {},
  ...children: Child[]
): HTMLElementTagNameMap[K] {
  const el = Object.assign(document.createElement(tag), props);
  for (const c of children) if (c) el.append(c);
  return el;
}

/** A read-only field with a Copy button, for the pairing link and code. */
function copyable(label: string, value: string, extra: Child = null): HTMLElement {
  const field = h("input", { readOnly: true, value, className: "copy-field" });
  field.addEventListener("focus", () => field.select());
  const copy = h("button", { type: "button", textContent: "Copy" });
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(value);
      copy.textContent = "Copied";
    } catch {
      // Selecting the field still lets the User press Ctrl+C.
      field.select();
      copy.textContent = "Press Ctrl+C";
    }
    setTimeout(() => (copy.textContent = "Copy"), 2000);
  });
  return h("div", { className: "row" }, h("label", { textContent: label }), h("div", { className: "field" }, field, copy, extra));
}

let shownPairing = "";

/** Shows where the plugin stands with the Host, and lets the User pair. */
export function renderPairing(el: HTMLElement, view: PairingView, inspector: Inspector) {
  // Re-rendering would drop what the User is typing; only do it on a change.
  const key = JSON.stringify(view);
  if (key === shownPairing) return;
  shownPairing = key;

  const hostInput = h("input", { type: "url", value: view.host, placeholder: "https://music.example.org" });
  const pair = h("button", { type: "button", textContent: view.state === "paired" ? "Pair again" : "Pair" });
  pair.addEventListener("click", () => inspector.request({ type: "pair", host: hostInput.value }));
  hostInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") pair.click();
  });
  const hostRow = h("div", { className: "row" }, h("label", { textContent: "Host" }), h("div", { className: "field" }, hostInput, pair));

  const parts: Child[] = [];
  switch (view.state) {
    case "unpaired":
      parts.push(hostRow);
      parts.push(view.reason ? h("p", { className: "reason", textContent: view.reason }) : null);
      parts.push(h("p", { className: "hint", textContent: "Enter your acoustic-bot Host's URL and press Pair." }));
      break;
    case "asking":
      parts.push(h("p", { textContent: `Asking ${view.host} for a code…` }));
      break;
    case "waiting": {
      const open = h("button", { type: "button", textContent: "Open" });
      open.addEventListener("click", () => inspector.openUrl(view.verificationUrl));
      parts.push(
        h("p", { textContent: "Approve this code in acoustic-bot's web UI. The link opens the page with the code filled in." }),
        copyable("Code", view.userCode),
        copyable("Link", view.verificationUrl, open),
        h("p", { className: "hint", textContent: "Waiting for approval…" }),
      );
      break;
    }
    case "paired": {
      const unpair = h("button", { type: "button", textContent: "Unpair" });
      unpair.addEventListener("click", () => inspector.request({ type: "unpair" }));
      parts.push(
        h("p", { textContent: `Paired with ${view.host}.` }),
        h("details", {}, h("summary", { textContent: "Pair with another Host" }), hostRow, h("div", { className: "row" }, unpair)),
      );
      break;
    }
  }
  el.replaceChildren(...parts.filter((p): p is Node | string => !!p));
}

/** Shows why the key's last press failed, or nothing. */
export function renderRefusal(el: HTMLElement, reason: string | null) {
  el.hidden = !reason;
  el.textContent = reason ? `Last press: ${reason}` : "";
}

/**
 * Fills a select with first (if given) and the choices, selecting the
 * option with value selected. A selected value the list lacks is kept as
 * fallbackName, so that a key's setting shows even when the Host can't list.
 */
export function fillSelect(
  select: HTMLSelectElement,
  choices: Choices | undefined,
  selected: string,
  first: { value: string; name: string } | null,
  fallbackName: string,
) {
  const options = (choices?.items ?? []).map((c) => h("option", { value: String(c.id), textContent: c.name }));
  if (first) options.unshift(h("option", { value: first.value, textContent: first.name }));
  if (selected && !options.some((o) => o.value === selected)) {
    options.push(h("option", { value: selected, textContent: fallbackName }));
  }
  select.replaceChildren(...options);
  select.value = selected;
}
