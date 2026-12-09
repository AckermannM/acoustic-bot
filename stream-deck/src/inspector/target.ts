// The property inspector of the playback keys (ui/target.html for Stop
// Sounds, Skip, Pause/Resume and Now playing; ui/volume.html adds the step).
import type { InspectorState } from "../inspector-protocol";
import type { JsonObject } from "../streamdeck";
import { onConnect, type Inspector } from "./connection";
import { fillSelect, renderPairing, renderRefusal } from "./panels";

const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const pairing = byId<HTMLElement>("pairing");
const refusal = byId<HTMLElement>("refusal");
const instance = byId<HTMLSelectElement>("instance");
const instanceError = byId<HTMLElement>("instance-error");
/** Only on the Volume keys' page. */
const step = document.getElementById("step") as HTMLInputElement | null;

const defaultStep = 10;
const whereIAm = { value: "", name: "Where I am" };
let last: InspectorState | null = null;
let current: Inspector | null = null;

function renderSettings(settings: JsonObject) {
  const pinned = typeof settings.instance === "number" ? settings.instance : null;
  fillSelect(instance, last?.instances, pinned === null ? "" : String(pinned), whereIAm, `Instance ${pinned}`);
  // Don't overwrite what the User is typing.
  if (step && document.activeElement !== step) {
    step.value = String(typeof settings.step === "number" ? settings.step : defaultStep);
  }
}

onConnect({
  state(s, inspector) {
    current = inspector;
    last = s;
    renderPairing(pairing, s.pairing, inspector);
    renderRefusal(refusal, s.refusal);
    instanceError.hidden = !s.instances?.error;
    instanceError.textContent = s.instances?.error ?? "";
    renderSettings(inspector.settings);
  },
  settings(s, inspector) {
    current = inspector;
    renderSettings(s);
  },
});

function save() {
  if (!current) return;
  const next: JsonObject = { instance: instance.value ? Number(instance.value) : null };
  if (step) {
    const n = Math.round(Number(step.value));
    next.step = Number.isFinite(n) && n >= 1 && n <= 100 ? n : defaultStep;
  }
  current.setSettings(next);
}

instance.addEventListener("change", save);
step?.addEventListener("change", save);
