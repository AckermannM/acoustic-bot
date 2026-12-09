// The Play Sound key's property inspector (ui/play-sound.html).
import type { InspectorState } from "../inspector-protocol";
import type { JsonObject } from "../streamdeck";
import { onConnect, type Inspector } from "./connection";
import { fillSelect, renderPairing, renderRefusal } from "./panels";

const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const pairing = byId<HTMLElement>("pairing");
const refusal = byId<HTMLElement>("refusal");
const sound = byId<HTMLSelectElement>("sound");
const soundError = byId<HTMLElement>("sound-error");
const instance = byId<HTMLSelectElement>("instance");
const instanceError = byId<HTMLElement>("instance-error");

const whereIAm = { value: "", name: "Where I am" };
let last: InspectorState | null = null;
let current: Inspector | null = null;

type Picked = { sound: { id: number; name: string } | null; instance: number | null };

function picked(settings: JsonObject): Picked {
  const s = settings.sound as Picked["sound"] | undefined;
  return { sound: s ?? null, instance: typeof settings.instance === "number" ? settings.instance : null };
}

function renderSettings(settings: JsonObject) {
  const p = picked(settings);
  fillSelect(sound, last?.sounds, p.sound ? String(p.sound.id) : "", { value: "", name: "Pick a Sound…" }, p.sound?.name ?? "");
  fillSelect(instance, last?.instances, p.instance === null ? "" : String(p.instance), whereIAm, `Instance ${p.instance}`);
}

function showError(el: HTMLElement, error: string | null | undefined) {
  el.hidden = !error;
  el.textContent = error ?? "";
}

onConnect({
  state(s, inspector) {
    current = inspector;
    last = s;
    renderPairing(pairing, s.pairing, inspector);
    renderRefusal(refusal, s.refusal);
    showError(soundError, s.sounds?.error);
    showError(instanceError, s.instances?.error);
    renderSettings(inspector.settings);
  },
  settings(s, inspector) {
    current = inspector;
    renderSettings(s);
  },
});

function save() {
  if (!current) return;
  const id = Number(sound.value);
  const name = sound.selectedOptions[0]?.textContent ?? "";
  const next = {
    sound: sound.value ? { id, name } : null,
    instance: instance.value ? Number(instance.value) : null,
  };
  current.setSettings(next);
}

sound.addEventListener("change", save);
instance.addEventListener("change", save);
