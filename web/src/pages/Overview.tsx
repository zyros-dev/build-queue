import type { State, Worker } from "../clients/types";
import { JobRow } from "../components/JobRow";
import { Box, Empty, PageHead } from "../components/Layout";
import { Bar } from "../components/Meter";
import { StatusIcon } from "../components/StatusIcon";
import { reservedMemory, usedCores } from "../lib/cores";
import { bytes, percent } from "../lib/format";
import { t } from "../locales";
import { href } from "../state/route";

/** Pure: disk use against the budget if one is set, else against the whole disk. */
export function diskOf(worker: Worker): { used: number; total: number; full: boolean } {
  const total = worker.disk_budget_bytes || worker.live.disk_total;
  return { used: worker.live.disk, total, full: total > 0 && percent(worker.live.disk, total) >= 90 };
}

function WorkerLine({ worker }: { worker: Worker }) {
  const cores = usedCores(worker.running);
  const mem = reservedMemory(worker.running, worker.mem_bytes);
  const disk = diskOf(worker);
  return (
    <tr>
      <td>
        <span className="st">
          <StatusIcon
            kind={worker.online ? "online" : "offline"}
            label={worker.online ? t("worker.online") : t("worker.offline")}
          />
          <a href={href("workers", worker.id)}>{worker.name}</a>
        </span>
      </td>
      <td className="cell num">
        <Bar used={cores} total={worker.cores} />
        {cores} / {worker.cores}
      </td>
      <td className="cell num">
        <Bar used={mem} total={worker.mem_bytes} />
        {bytes(mem)} / {bytes(worker.mem_bytes)}
      </td>
      <td className="cell num">
        <Bar used={disk.used} total={disk.total} warn={disk.full} />
        {disk.total ? `${percent(disk.used, disk.total)}%` : "–"}
      </td>
      <td className="r num">{worker.running.length}</td>
    </tr>
  );
}

export function Overview({ state }: { state: State }) {
  const running = state.workers.flatMap((worker) => worker.running);
  const waiting = state.queue.slice(0, 5);
  return (
    <>
      <PageHead title={t("nav.overview")} />
      <Box title={t("overview.workers")} right={<a href={href("workers")}>{t("overview.all")}</a>}>
        {state.workers.length === 0 ? (
          <Empty text={t("workers.none")} />
        ) : (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  <th>{t("col.worker")}</th>
                  <th>{t("col.cores")}</th>
                  <th>{t("col.memory")}</th>
                  <th>{t("col.disk")}</th>
                  <th className="r">{t("col.builds")}</th>
                </tr>
              </thead>
              <tbody>
                {state.workers.map((worker) => (
                  <WorkerLine key={worker.id} worker={worker} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Box>
      <Box
        title={t("overview.now", { running: running.length, waiting: state.queue.length })}
        right={<a href={href("queue")}>{t("overview.all")}</a>}
      >
        {running.length + waiting.length === 0 && <Empty text={t("queue.idle")} />}
        {running.map((job) => (
          <JobRow key={job.id} job={job} now={state.now} />
        ))}
        {waiting.map((job) => (
          <JobRow key={job.id} job={job} now={state.now} />
        ))}
      </Box>
      <Box title={t("overview.recent")} right={<a href={href("history")}>{t("overview.all")}</a>}>
        {state.recent.length === 0 && <Empty text={t("history.none")} />}
        {state.recent.slice(0, 5).map((job) => (
          <JobRow key={job.id} job={job} now={state.now} />
        ))}
      </Box>
    </>
  );
}
