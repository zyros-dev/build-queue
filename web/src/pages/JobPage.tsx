import { useEffect, useRef, useState } from "react";
import { api } from "../clients/api";
import type { Job, State } from "../clients/types";
import { Box, ErrorNote, PageHead } from "../components/Layout";
import { StatusIcon } from "../components/StatusIcon";
import { bytes, duration } from "../lib/format";
import { t } from "../locales";
import { useAction, useJob } from "../state/queries";

// Strips terminal colour codes; the log is shown as plain text.
// biome-ignore lint/suspicious/noControlCharactersInRegex: matching the escape character is the point
const ANSI = /\u001b\[[0-9;?]*[A-Za-z]/g;

function Log({ id }: { id: number }) {
  const [text, setText] = useState("");
  const [error, setError] = useState<unknown>(null);
  const box = useRef<HTMLPreElement>(null);
  const stick = useRef(true);
  useEffect(() => {
    const abort = new AbortController();
    setText("");
    api
      .followLogs(id, (piece) => setText((old) => old + piece.replace(ANSI, "")), abort.signal)
      .catch((err: unknown) => {
        if (!abort.signal.aborted) setError(err);
      });
    return () => abort.abort();
  }, [id]);
  useEffect(() => {
    const el = box.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [text]);
  return (
    <>
      <ErrorNote error={error} />
      <pre
        ref={box}
        className="log"
        onScroll={(e) => {
          const el = e.currentTarget;
          stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}
      >
        {text || t("job.noOutput")}
      </pre>
    </>
  );
}

/** Pure: the rows of the facts list for a build. */
export function facts(job: Job, now: number): [string, string][] {
  const rows: [string, string][] = [
    [t("col.workspace"), job.workspace],
    [t("col.by"), job.user],
    [t("col.worker"), job.worker || "–"],
    [t("job.snapshot"), job.snapshot],
  ];
  if (job.status === "queued") rows.push([t("job.waiting"), duration(now - job.created_at)]);
  if (job.started_at) {
    rows.push([t("col.cores"), String(job.cpuset.length)]);
    rows.push([t("job.reserved"), job.alone ? t("job.alone") : bytes(job.mem_bytes)]);
    rows.push([t("job.waitedFor"), duration(job.started_at - job.created_at)]);
    rows.push([t("col.took"), duration((job.finished_at || now) - job.started_at)]);
  }
  if (job.peak_mem_bytes) rows.push([t("col.peak"), bytes(job.peak_mem_bytes)]);
  if (job.finished_at && job.started_at) rows.push([t("job.exit"), String(job.exit_code)]);
  return rows;
}

export function JobPage({ id, state }: { id: number; state: State }) {
  const query = useJob(id);
  const cancel = useAction(api.cancelJob);
  const [downloadError, setDownloadError] = useState<unknown>(null);
  const job = query.data?.job;
  const download = async () => {
    try {
      const url = URL.createObjectURL(await api.artifacts(id));
      const link = document.createElement("a");
      link.href = url;
      link.download = `build-${id}-artifacts.tar`;
      link.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setDownloadError(err);
    }
  };
  if (!job) {
    return (
      <>
        <PageHead title={t("job.title", { id })} />
        <ErrorNote error={query.error} />
      </>
    );
  }
  const active = job.status === "queued" || job.status === "running";
  const mine = state.me.admin || job.user_id === state.me.id;
  return (
    <>
      <PageHead title={`${t("job.title", { id })} · ${job.workspace}`}>
        <span className="acts">
          {query.data?.has_artifacts && (
            <button type="button" className="btn" onClick={download}>
              {t("job.artifacts")}
            </button>
          )}
          {active && mine && (
            <button
              type="button"
              className="btn"
              disabled={cancel.isPending}
              onClick={() => cancel.mutate(id)}
            >
              {t("action.cancel")}
            </button>
          )}
        </span>
      </PageHead>
      <ErrorNote error={cancel.error ?? downloadError} />
      <div className="jobgrid">
        <Box
          title={
            <span className="st">
              <StatusIcon kind={job.status} label="" />
              {t(`status.${job.status}`)}
            </span>
          }
        >
          {job.status === "queued" && job.wait_reason && <div className="alert">{job.wait_reason}</div>}
          {job.error && <div className="alert bad">{job.error}</div>}
          <dl>
            {facts(job, state.now).map(([name, value]) => (
              <div className="fact" key={name}>
                <dt>{name}</dt>
                <dd className="num">{value}</dd>
              </div>
            ))}
          </dl>
        </Box>
        <Log id={id} />
      </div>
    </>
  );
}
