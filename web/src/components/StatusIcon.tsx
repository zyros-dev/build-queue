import { color } from "../theme";

export type IconKind = "running" | "queued" | "passed" | "failed" | "cancelled" | "online" | "offline";

const paths: Record<IconKind, { d: string; tone: Parameters<typeof color>[0]; spin?: boolean }> = {
  running: { d: "M8 2a6 6 0 1 0 6 6", tone: "blue", spin: true },
  queued: { d: "M8 2a6 6 0 1 0 0 12A6 6 0 0 0 8 2zm0 3v3.2l2 1.3", tone: "amber" },
  passed: { d: "M8 2a6 6 0 1 0 0 12A6 6 0 0 0 8 2zM5.4 8.2l1.8 1.8 3.4-3.8", tone: "green" },
  failed: { d: "M8 2a6 6 0 1 0 0 12A6 6 0 0 0 8 2zM6 6l4 4m0-4l-4 4", tone: "red" },
  cancelled: { d: "M8 2a6 6 0 1 0 0 12A6 6 0 0 0 8 2zM4 12l8-8", tone: "grey" },
  online: { d: "M8 5a3 3 0 1 0 0 6a3 3 0 0 0 0-6z", tone: "green" },
  offline: { d: "M8 5a3 3 0 1 0 0 6a3 3 0 0 0 0-6z", tone: "grey" },
};

export function StatusIcon({ kind, label }: { kind: IconKind; label: string }) {
  const icon = paths[kind];
  const solid = kind === "online" || kind === "offline";
  return (
    <svg className={`ic${icon.spin ? " spin" : ""}`} viewBox="0 0 16 16" role="img" aria-label={label}>
      <path
        d={icon.d}
        fill={solid ? color(icon.tone) : "none"}
        stroke={color(icon.tone)}
        strokeWidth="1.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}
