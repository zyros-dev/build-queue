// Pure geometry for the history charts.
export interface Point {
  ts: number;
  value: number;
}

export const WIDTH = 600;
export const HEIGHT = 52;

/** SVG paths (line and filled area) for points in [from, to], broken where data is missing. */
export function chartPaths(
  points: Point[],
  from: number,
  to: number,
  max: number,
  gap: number,
): { line: string; area: string } {
  const span = Math.max(1, to - from);
  const top = Math.max(max, 1e-9);
  const x = (ts: number) => ((ts - from) / span) * WIDTH;
  const y = (value: number) => HEIGHT - 1 - (Math.min(value, top) / top) * (HEIGHT - 4);
  let line = "";
  let area = "";
  let start = -1;
  points.forEach((point, i) => {
    const prev = points[i - 1];
    const px = x(point.ts).toFixed(1);
    const py = y(point.value).toFixed(1);
    if (!prev || point.ts - prev.ts > gap) {
      if (prev && start >= 0) area += `L${x(prev.ts).toFixed(1)} ${HEIGHT}Z`;
      line += `M${px} ${py}`;
      area += `M${px} ${HEIGHT}L${px} ${py}`;
      start = i;
    } else {
      line += `L${px} ${py}`;
      area += `L${px} ${py}`;
    }
  });
  const last = points[points.length - 1];
  if (last && start >= 0) area += `L${x(last.ts).toFixed(1)} ${HEIGHT}Z`;
  return { line, area };
}

/** The point closest to a time, or undefined when there are none. */
export function nearest(points: Point[], ts: number): Point | undefined {
  let best: Point | undefined;
  for (const point of points) if (!best || Math.abs(point.ts - ts) < Math.abs(best.ts - ts)) best = point;
  return best;
}
