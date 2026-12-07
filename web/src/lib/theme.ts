// Dark/light mode. "system" follows the browser's prefers-color-scheme;
// "light" and "dark" override it. index.html applies the stored choice
// before first paint.

export type Theme = "system" | "light" | "dark";

const key = "acoustic-bot.theme";

export function loadTheme(): Theme {
  try {
    const t = localStorage.getItem(key);
    if (t === "light" || t === "dark") return t;
  } catch {
    // Storage blocked: fall back to the system setting.
  }
  return "system";
}

export function applyTheme(t: Theme): void {
  const root = document.documentElement;
  if (t === "system") delete root.dataset.theme;
  else root.dataset.theme = t;
  try {
    if (t === "system") localStorage.removeItem(key);
    else localStorage.setItem(key, t);
  } catch {
    // Storage blocked: the choice lasts for this page only.
  }
}
