// Every piece of text on the page comes from a locale JSON file, looked up by
// key. To add a language, add a JSON file with the same keys and list it here.
import en from "./en.json";

export type TextKey = keyof typeof en;
type Vars = Record<string, string | number>;

const locales: Record<string, Record<TextKey, string>> = { en };
let current: Record<TextKey, string> = en;

export function setLocale(name: string): void {
  current = locales[name] ?? en;
}

/** Looks up a text by key and fills in {placeholders}. */
export function t(key: TextKey, vars?: Vars): string {
  const text = current[key] ?? en[key] ?? key;
  if (!vars) return text;
  return text.replace(/\{(\w+)\}/g, (whole, name: string) => (name in vars ? String(vars[name]) : whole));
}
