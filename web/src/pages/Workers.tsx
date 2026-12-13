import { type FormEvent, useState } from "react";
import { api } from "../clients/api";
import type { Sample, State, Worker } from "../clients/types";
import { Chart } from "../components/Chart";
import { CoreMap } from "../components/CoreMap";
import { JobRow } from "../components/JobRow";
import { Box, Empty, ErrorNote, PageHead } from "../components/Layout";
import { Meter } from "../components/Meter";
import { StatusIcon } from "../components/StatusIcon";
import { reservedMemory, usedCores } from "../lib/cores";
import { bytes, clock, duration, percent, span } from "../lib/format";
import { PRESETS, type Range, resolve, zoomIn, zoomOut } from "../lib/range";
import { t } from "../locales";
import { useAction, useMetrics } from "../state/queries";
import { href } from "../state/route";
import { color, jobColor } from "../theme";
import { diskOf } from "./Overview";

const GB = 2 ** 30;

function Details({ worker, now }: { worker: Worker; now: number }) {
  const cores = usedCores(worker.running);
  const mem = reservedMemory(worker.running, worker.mem_bytes);
  const disk = diskOf(worker);
  const live = worker.live;
  return (
    <Box
      title={
        <span className="st">
          <StatusIcon kind={worker.online ? "online" : "offline"} label="" />
          {worker.name}
        </span>
      }
      right={
        <span className="muted small">
          {worker.address === "local" ? t("worker.thisMachine") : worker.address} · {worker.os} ·{" "}
          {worker.arch}
        </span>
      }
    >
      {!worker.online && (
        <div className="alert">
          {t("worker.offlineNote", { reason: worker.last_error || t("worker.checking") })}
        </div>
      )}
      <div className="wbody">
        <div className="m">
          <span className="muted">{t("col.cores")}</span>
          <CoreMap cores={worker.cores} running={worker.running} />
          <span className="v num">{t("cores.summary", { used: cores, total: worker.cores })}</span>
        </div>
        <Meter
          label={t("col.memory")}
          used={mem}
          total={worker.mem_bytes}
          text={`${bytes(mem)} / ${bytes(worker.mem_bytes)}`}
        />
        {worker.gpu && (
          <>
            <Meter label={t("col.gpu")} used={live.gpu} total={100} text={`${Math.round(live.gpu)}%`} />
            <Meter
              label={t("col.vram")}
              used={live.vram}
              total={live.vram_total}
              text={`${bytes(live.vram)} / ${bytes(live.vram_total)}`}
            />
          </>
        )}
        <Meter
          label={t("col.disk")}
          used={disk.used}
          total={disk.total}
          warn={disk.full}
          text={`${bytes(disk.used)} / ${bytes(disk.total)}${worker.disk_budget_bytes ? ` ${t("worker.budget")}` : ""}`}
        />
      </div>
      {disk.full && (
        <div className="alert">
          {t("worker.diskFull", { pct: percent(disk.used, disk.total) })}{" "}
          <a href={href("workspaces")}>{t("worker.reviewCaches")}</a>
        </div>
      )}
      {worker.running.map((job, index) => (
        <JobRow key={job.id} job={job} now={now} swatch={jobColor(index)} />
      ))}
      {worker.running.length === 0 && <Empty text={t("worker.idle")} />}
    </Box>
  );
}

function HistoryCharts({ worker, now }: { worker: Worker; now: number }) {
  const [range, setRange] = useState<Range>({ last: 3600 });
  const { from, to } = resolve(range, now);
  const metrics = useMetrics(worker.id, from, to, "last" in range);
  const points = metrics.data?.points ?? [];
  const gap = (metrics.data?.bucket ?? 2) * 3 + 60;
  const series = (pick: (s: Sample) => number) => points.map((s) => ({ ts: s.ts, value: pick(s) }));
  const zoom = (a: number, b: number) => setRange(zoomIn(a, b));
  const diskTotal = worker.disk_budget_bytes || worker.live.disk_total || 1;
  const common = { from, to, gap, onZoom: zoom };
  return (
    <Box
      title={t("charts.title")}
      right={
        <span className="ranges">
          {PRESETS.map((seconds) => (
            <button
              key={seconds}
              type="button"
              className="btn sm rg"
              aria-pressed={"last" in range && range.last === seconds}
              onClick={() => setRange({ last: seconds })}
            >
              {span(seconds)}
            </button>
          ))}
          <button type="button" className="btn sm" onClick={() => setRange(zoomOut(range, now))}>
            {t("charts.zoomOut")}
          </button>
        </span>
      }
    >
      <ErrorNote error={metrics.error} />
      <Chart
        {...common}
        label={t("charts.cores")}
        points={series((s) => s.cores_max)}
        max={worker.cores}
        tone={color("blue")}
        format={(v) => t("job.cores", { n: Math.round(v) })}
      />
      <Chart
        {...common}
        label={t("charts.memory")}
        points={series((s) => s.mem_max)}
        max={worker.mem_bytes}
        tone={color("j3")}
        format={bytes}
      />
      {worker.gpu && (
        <>
          <Chart
            {...common}
            label={t("charts.gpu")}
            points={series((s) => s.gpu)}
            max={100}
            tone={color("j4")}
            format={(v) => `${Math.round(v)}%`}
          />
          <Chart
            {...common}
            label={t("charts.vram")}
            points={series((s) => s.vram)}
            max={worker.live.vram_total || 1}
            tone={color("j6")}
            format={bytes}
          />
        </>
      )}
      <Chart
        {...common}
        label={t("charts.disk")}
        points={series((s) => s.disk)}
        max={diskTotal}
        tone={color("j2")}
        format={bytes}
      />
      <div className="axis num">
        <span>{clock(from, to - from)}</span>
        <span>{t("charts.hint", { res: duration(metrics.data?.bucket ?? 2) })}</span>
        <span>{clock(to, to - from)}</span>
      </div>
    </Box>
  );
}

function Manage({ worker }: { worker: Worker }) {
  const update = useAction((input: { gpu: boolean; disk_budget_bytes: number }) =>
    api.updateWorker(worker.id, input),
  );
  const remove = useAction(api.deleteWorker);
  const [budget, setBudget] = useState(
    worker.disk_budget_bytes ? String(Math.round(worker.disk_budget_bytes / GB)) : "",
  );
  const [gpu, setGpu] = useState(worker.gpu);
  const save = (event: FormEvent) => {
    event.preventDefault();
    update.mutate({ gpu, disk_budget_bytes: Math.max(0, Number(budget) || 0) * GB });
  };
  return (
    <Box title={t("worker.manage", { name: worker.name })}>
      <ErrorNote error={update.error ?? remove.error} />
      <form onSubmit={save}>
        <div className="f">
          <label htmlFor="budget">
            <b>{t("worker.budgetLabel")}</b>
            <span className="muted small">{t("worker.budgetHelp")}</span>
          </label>
          <input
            id="budget"
            inputMode="numeric"
            placeholder={t("worker.wholeDisk")}
            value={budget}
            onChange={(e) => setBudget(e.target.value)}
          />
        </div>
        <div className="f">
          <label htmlFor="gpu">
            <b>{t("worker.gpuLabel")}</b>
            <span className="muted small">{t("worker.gpuHelp")}</span>
          </label>
          <select id="gpu" value={gpu ? "yes" : "no"} onChange={(e) => setGpu(e.target.value === "yes")}>
            <option value="no">{t("word.no")}</option>
            <option value="yes">{t("word.yes")}</option>
          </select>
        </div>
        <div className="f">
          <span />
          <span className="acts end">
            <button
              type="button"
              className="btn"
              disabled={remove.isPending}
              onClick={() =>
                window.confirm(t("worker.confirmRemove", { name: worker.name })) && remove.mutate(worker.id)
              }
            >
              {t("worker.remove")}
            </button>
            <button type="submit" className="btn go" disabled={update.isPending}>
              {t("action.save")}
            </button>
          </span>
        </div>
      </form>
    </Box>
  );
}

function AddWorker() {
  const add = useAction(api.addWorker);
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [budget, setBudget] = useState("");
  const [gpu, setGpu] = useState(false);
  const submit = (event: FormEvent) => {
    event.preventDefault();
    add.mutate(
      { name, address: address || "local", gpu, disk_budget_bytes: Math.max(0, Number(budget) || 0) * GB },
      { onSuccess: () => setName("") },
    );
  };
  return (
    <Box title={t("worker.add")}>
      <ErrorNote error={add.error} />
      <form onSubmit={submit}>
        <div className="f">
          <label htmlFor="w-name">
            <b>{t("worker.nameLabel")}</b>
          </label>
          <input id="w-name" required value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="f">
          <label htmlFor="w-addr">
            <b>{t("worker.addressLabel")}</b>
            <span className="muted small">{t("worker.addressHelp")}</span>
          </label>
          <input
            id="w-addr"
            placeholder="ssh://user@host"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
          />
        </div>
        <div className="f">
          <label htmlFor="w-budget">
            <b>{t("worker.budgetLabel")}</b>
            <span className="muted small">{t("worker.budgetHelp")}</span>
          </label>
          <input
            id="w-budget"
            inputMode="numeric"
            placeholder={t("worker.wholeDisk")}
            value={budget}
            onChange={(e) => setBudget(e.target.value)}
          />
        </div>
        <div className="f">
          <label htmlFor="w-gpu">
            <b>{t("worker.gpuLabel")}</b>
            <span className="muted small">{t("worker.gpuHelp")}</span>
          </label>
          <select id="w-gpu" value={gpu ? "yes" : "no"} onChange={(e) => setGpu(e.target.value === "yes")}>
            <option value="no">{t("word.no")}</option>
            <option value="yes">{t("word.yes")}</option>
          </select>
        </div>
        <div className="f">
          <span />
          <span className="acts end">
            <button type="submit" className="btn go" disabled={add.isPending}>
              {add.isPending ? t("worker.adding") : t("worker.add")}
            </button>
          </span>
        </div>
      </form>
    </Box>
  );
}

export function Workers({ state, selected }: { state: State; selected: string }) {
  const worker = state.workers.find((w) => String(w.id) === selected) ?? state.workers[0];
  return (
    <>
      <PageHead title={t("nav.workers")} />
      {state.workers.length === 0 && <p className="note">{t("workers.none")}</p>}
      {worker && (
        <>
          <div className="wtabs">
            {state.workers.map((w) => (
              <a
                key={w.id}
                href={href("workers", w.id)}
                aria-current={w.id === worker.id ? "page" : undefined}
              >
                <StatusIcon
                  kind={w.online ? "online" : "offline"}
                  label={w.online ? t("worker.online") : t("worker.offline")}
                />
                {w.name}
                <span className="muted num">{w.cores}</span>
              </a>
            ))}
          </div>
          <Details worker={worker} now={state.now} />
          <HistoryCharts key={worker.id} worker={worker} now={state.now} />
          {state.me.admin && <Manage key={`m${worker.id}`} worker={worker} />}
        </>
      )}
      {state.me.admin && <AddWorker />}
    </>
  );
}
