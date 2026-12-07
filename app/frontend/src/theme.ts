// The theme: the user's accent on :root, from which theme.css derives the
// rest; and the language.

import type { Settings } from "./mygo";
import { setLanguage } from "./i18n";
import { platform } from "./lib";

/** The mockup's accent options, and CatVinci navy. */
export const accents: [string, string][] = [
  ["#0a64d8", "Blue"], ["#5e5ce6", "Indigo"], ["#30a46c", "Green"], ["#d97757", "Clay"], ["#1d2b3a", "Navy"],
];
export const defaultAccent = "#0a64d8";

export function applyTheme(s: Settings | null) {
  const root = document.documentElement;
  const accent = /^#[0-9a-f]{6}$/i.test(s?.accent ?? "") ? s!.accent!.toLowerCase() : defaultAccent;
  root.style.setProperty("--accent-user", accent);
  root.dataset.accent = accent;
  setLanguage(s?.language, platform.language);
}
