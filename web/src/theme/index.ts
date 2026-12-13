// Every colour on the page comes from one of these JSON files, looked up by
// key and exposed to the stylesheet as a CSS variable of the same name.
// To add a colour scheme, add a JSON file with the same keys and list it here.
import dark from "./dark.json";
import light from "./light.json";

export type ThemeName = "light" | "dark";
export type ColorKey = keyof typeof light;

const themes: Record<ThemeName, Record<ColorKey, string>> = { light, dark };

export const jobColorCount = 6;

/** The CSS reference for a colour key, e.g. color("accent") -> "var(--accent)". */
export const color = (key: ColorKey): string => `var(--${key})`;

/** The colour for the nth running build on a worker. */
export const jobColor = (index: number): string => color(`j${(index % jobColorCount) + 1}` as ColorKey);

export function applyTheme(name: ThemeName): void {
  const root = document.documentElement;
  for (const [key, value] of Object.entries(themes[name])) root.style.setProperty(`--${key}`, value);
  root.dataset.theme = name;
  root.style.colorScheme = name;
}
