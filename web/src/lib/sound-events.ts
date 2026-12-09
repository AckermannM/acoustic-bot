// Changes to the Sounds as the Host's live events tell of them. The one
// WebSocket belongs to Instances (instances.svelte.ts), which passes the
// Sounds' events on here for whoever shows the Sounds. An event carries no
// Sounds: listeners fetch them again.

const listeners = new Set<() => void>();

/** Calls f on every change to the Sounds; returns a function that stops. */
export function onSoundsChange(f: () => void) {
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
}

/** Tells every listener that the Sounds changed, or may have. */
export function soundsChanged() {
  for (const f of listeners) f();
}
