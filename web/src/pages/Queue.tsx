import { api } from "../clients/api";
import type { Job, State } from "../clients/types";
import { JobRow } from "../components/JobRow";
import { Box, Empty, ErrorNote, PageHead } from "../components/Layout";
import { t } from "../locales";
import { useAction } from "../state/queries";

export function Queue({ state }: { state: State }) {
  const cancel = useAction(api.cancelJob);
  const running = state.workers.flatMap((worker) => worker.running);
  const mine = (job: Job) => state.me.admin || job.user_id === state.me.id;
  const button = (job: Job) =>
    mine(job) ? (
      <button
        type="button"
        className="btn sm"
        disabled={cancel.isPending}
        onClick={() => cancel.mutate(job.id)}
      >
        {t("action.cancel")}
      </button>
    ) : undefined;
  return (
    <>
      <PageHead title={t("nav.queue")} />
      <p className="note">{t("queue.note")}</p>
      <ErrorNote error={cancel.error} />
      <Box title={t("queue.running", { n: running.length })}>
        {running.length === 0 && <Empty text={t("queue.noneRunning")} />}
        {running.map((job) => (
          <JobRow key={job.id} job={job} now={state.now} action={button(job)} />
        ))}
      </Box>
      <Box title={t("queue.waiting", { n: state.queue.length })}>
        {state.queue.length === 0 && <Empty text={t("queue.noneWaiting")} />}
        {state.queue.map((job) => (
          <JobRow key={job.id} job={job} now={state.now} action={button(job)} />
        ))}
      </Box>
    </>
  );
}
