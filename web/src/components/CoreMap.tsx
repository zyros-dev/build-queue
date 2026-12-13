import type { Job } from "../clients/types";
import { coreClass, coreOwners } from "../lib/cores";
import { t } from "../locales";
import { jobColor } from "../theme";

/** One cell per core, coloured by the build that holds it. */
export function CoreMap({ cores, running }: { cores: number; running: Job[] }) {
  const owners = coreOwners(cores, running);
  const used = owners.filter((owner) => owner >= 0).length;
  return (
    <div
      className={`cores ${coreClass(cores)}`}
      role="img"
      aria-label={t("cores.summary", { used, total: cores })}
    >
      {owners.map((owner, core) => (
        <span key={core} className="core" style={owner >= 0 ? { background: jobColor(owner) } : undefined} />
      ))}
    </div>
  );
}
