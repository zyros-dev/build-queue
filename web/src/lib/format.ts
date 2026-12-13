// Pure formatting helpers. No state, no side effects.
import { t } from "../locales";

export function bytes(n: number): string {
  if (n >= 2 ** 40) return `${(n / 2 ** 40).toFixed(1)} TB`;
  if (n >= 2 ** 30) return `${(n / 2 ** 30).toFixed(n >= 100 * 2 ** 30 ? 0 : 1)} GB`;
  if (n >= 2 ** 20) return `${Math.round(n / 2 ** 20)} MB`;
  if (n > 0) return `${Math.max(1, Math.round(n / 2 ** 10))} KB`;
  return "0";
}

export function duration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return t("time.s", { s });
  if (s < 3600) return t("time.ms", { m: Math.floor(s / 60), s: String(s % 60).padStart(2, "0") });
  if (s < 86400) return t("time.hm", { h: Math.floor(s / 3600), m: Math.floor((s % 3600) / 60) });
  return t("time.dh", { d: Math.floor(s / 86400), h: Math.floor((s % 86400) / 3600) });
}

/** A round span such as a chart range: "6 h" or "14 d". */
export function span(seconds: number): string {
  if (seconds % 86400 === 0 && seconds > 86400) return t("time.d", { d: seconds / 86400 });
  if (seconds % 3600 === 0) return t("time.h", { h: seconds / 3600 });
  return duration(seconds);
}

export function ago(ts: number, now: number): string {
  if (!ts) return t("time.never");
  return t("time.ago", { d: duration(now - ts) });
}

export const percent = (used: number, total: number): number =>
  total > 0 ? Math.min(100, Math.round((used / total) * 100)) : 0;

export function clock(ts: number, spanSeconds: number): string {
  const d = new Date(ts * 1000);
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (spanSeconds <= 86400) return time;
  return `${d.toLocaleDateString([], { month: "short", day: "numeric" })} ${time}`;
}
