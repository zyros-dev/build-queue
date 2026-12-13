import { percent } from "../lib/format";

/** A labelled bar: name, fill, and the numbers as text. */
export function Meter({
  label,
  used,
  total,
  text,
  warn,
}: {
  label: string;
  used: number;
  total: number;
  text: string;
  warn?: boolean;
}) {
  return (
    <div className="m">
      <span className="muted">{label}</span>
      <div className={`long${warn ? " hi" : ""}`}>
        <i style={{ width: `${percent(used, total)}%` }} />
      </div>
      <span className="v num">{text}</span>
    </div>
  );
}

/** A short inline bar for table cells. */
export function Bar({ used, total, warn }: { used: number; total: number; warn?: boolean }) {
  return (
    <span className={`bar${warn ? " hi" : ""}`}>
      <i style={{ width: `${percent(used, total)}%` }} />
    </span>
  );
}
