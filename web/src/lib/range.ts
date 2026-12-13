// Pure helpers for the time range shown by the history charts.
export const PRESETS = [3600, 6 * 3600, 24 * 3600, 7 * 86400, 14 * 86400] as const;
export const MAX_SPAN = 14 * 86400;
export const MIN_SPAN = 60;

/** Either "the last N seconds" (follows the clock) or a fixed span. */
export type Range = { last: number } | { from: number; to: number };

/** The concrete span for a range. A sliding range moves in steps so it is not refetched every tick. */
export function resolve(range: Range, now: number): { from: number; to: number } {
  if ("from" in range) return range;
  const step = Math.max(2, Math.round(range.last / 400));
  const to = Math.floor(now / step) * step;
  return { from: to - range.last, to };
}

export function zoomIn(from: number, to: number): Range {
  if (to - from < MIN_SPAN) {
    const mid = Math.round((from + to) / 2);
    return { from: mid - MIN_SPAN / 2, to: mid + MIN_SPAN / 2 };
  }
  return { from, to };
}

export function zoomOut(range: Range, now: number): Range {
  if ("last" in range) return { last: Math.min(MAX_SPAN, range.last * 2) };
  const span = Math.min(MAX_SPAN, (range.to - range.from) * 2);
  const end = Math.min(now, Math.round((range.from + range.to) / 2 + span / 2));
  return end >= now - 5 ? { last: span } : { from: end - span, to: end };
}
