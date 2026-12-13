import { type PointerEvent, useRef, useState } from "react";
import { chartPaths, HEIGHT, nearest, type Point, WIDTH } from "../lib/chart";
import { clock } from "../lib/format";
import { t } from "../locales";

interface Props {
  label: string;
  points: Point[];
  max: number;
  from: number;
  to: number;
  gap: number;
  tone: string;
  format: (value: number) => string;
  onZoom: (from: number, to: number) => void;
}

/** A short time-series chart. Drag across it to zoom into that span. */
export function Chart({ label, points, max, from, to, gap, tone, format, onZoom }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<{ a: number; b: number } | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const { line, area } = chartPaths(points, from, to, max, gap);

  const fraction = (event: PointerEvent): number => {
    const rect = box.current?.getBoundingClientRect();
    if (!rect || rect.width === 0) return 0;
    return Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width));
  };
  const timeAt = (f: number): number => from + f * (to - from);

  const shown = hover === null ? points[points.length - 1] : nearest(points, timeAt(hover));
  return (
    <div className="ch">
      <div>
        <b>{label}</b>
        <span className="muted small num">
          {shown ? format(shown.value) : t("chart.noData")}
          {hover !== null && shown ? ` · ${clock(shown.ts, to - from)}` : ""}
        </span>
      </div>
      <div
        ref={box}
        className="plot"
        onPointerDown={(event) => {
          event.currentTarget.setPointerCapture(event.pointerId);
          const f = fraction(event);
          setDrag({ a: f, b: f });
        }}
        onPointerMove={(event) => {
          const f = fraction(event);
          setHover(f);
          if (drag) setDrag({ a: drag.a, b: f });
        }}
        onPointerUp={() => {
          if (drag && Math.abs(drag.b - drag.a) > 0.02) {
            onZoom(Math.floor(timeAt(Math.min(drag.a, drag.b))), Math.ceil(timeAt(Math.max(drag.a, drag.b))));
          }
          setDrag(null);
        }}
        onPointerLeave={() => setHover(null)}
      >
        <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} preserveAspectRatio="none" role="img" aria-label={label}>
          <path d={area} fill={tone} opacity="0.18" />
          <path d={line} fill="none" stroke={tone} strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
        </svg>
        {drag && (
          <span
            className="sel"
            style={{
              left: `${Math.min(drag.a, drag.b) * 100}%`,
              width: `${Math.abs(drag.b - drag.a) * 100}%`,
            }}
          />
        )}
        {hover !== null && !drag && <span className="cursor" style={{ left: `${hover * 100}%` }} />}
      </div>
      <span className="chm muted num">{format(max)}</span>
    </div>
  );
}
