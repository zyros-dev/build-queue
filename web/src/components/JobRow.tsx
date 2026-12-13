import type { ReactNode } from "react";
import type { Job } from "../clients/types";
import { ago, bytes, duration } from "../lib/format";
import { t } from "../locales";
import { href } from "../state/route";
import { StatusIcon } from "./StatusIcon";

const rowClass: Record<Job["status"], string> = {
  running: "run",
  queued: "wait",
  passed: "ok",
  failed: "bad",
  cancelled: "off",
};

/** Pure: the right-hand summary of a build. */
export function jobMeta(job: Job, now: number): string {
  if (job.status === "running") {
    const mem = job.alone ? t("job.alone") : bytes(job.mem_bytes);
    return `${t("job.cores", { n: job.cpuset.length })} · ${mem} · ${duration(now - job.started_at)}`;
  }
  if (job.status === "queued") return t("job.waited", { d: duration(now - job.created_at) });
  const ran = job.started_at ? duration(job.finished_at - job.started_at) : t("job.neverRan");
  return `${ran} · ${ago(job.finished_at, now)}`;
}

export function JobRow({
  job,
  now,
  swatch,
  action,
}: {
  job: Job;
  now: number;
  swatch?: string;
  action?: ReactNode;
}) {
  return (
    <div className={`row ${rowClass[job.status]}`}>
      <StatusIcon kind={job.status} label={t(`status.${job.status}`)} />
      <div>
        <a href={href("jobs", job.id)}>
          <b>#{job.id}</b> {job.workspace}
        </a>
        {swatch && <span className="swatch" style={{ background: swatch }} />}
        <div className="sub">
          {job.status === "queued" && job.wait_reason
            ? job.wait_reason
            : t("job.byOn", { user: job.user, worker: job.worker || t("job.noWorker") })}
          {job.status !== "queued" && job.error ? ` · ${job.error}` : ""}
        </div>
      </div>
      <div className="meta num">
        {jobMeta(job, now)}
        {action && <div className="acts">{action}</div>}
      </div>
    </div>
  );
}
