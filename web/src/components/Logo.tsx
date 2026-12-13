import { color } from "../theme";

/** The bq mark: a b and a q, the same shape turned half way round. */
export function Logo({ size = 22 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true">
      <rect x="3" y="4" width="4.5" height="18.75" rx="1" fill="currentColor" />
      <circle cx="10" cy="16.5" r="4" fill="none" stroke="currentColor" strokeWidth="4.5" />
      <circle cx="22" cy="15.5" r="4" fill="none" stroke={color("accent")} strokeWidth="4.5" />
      <rect x="24.5" y="9.25" width="4.5" height="18.75" rx="1" fill={color("accent")} />
    </svg>
  );
}
