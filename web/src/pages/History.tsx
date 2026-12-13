import { Box, Empty, ErrorNote, PageHead } from "../components/Layout";
import { StatusIcon } from "../components/StatusIcon";
import { ago, bytes, duration } from "../lib/format";
import { t } from "../locales";
import { useHistory } from "../state/queries";
import { href } from "../state/route";

export function History({ now }: { now: number }) {
  const history = useHistory(200);
  const jobs = history.data ?? [];
  return (
    <>
      <PageHead title={t("nav.history")} />
      <ErrorNote error={history.error} />
      <Box>
        {jobs.length === 0 ? (
          <Empty text={t("history.none")} />
        ) : (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  <th>{t("col.build")}</th>
                  <th>{t("col.result")}</th>
                  <th>{t("col.by")}</th>
                  <th>{t("col.worker")}</th>
                  <th className="r">{t("col.took")}</th>
                  <th className="r">{t("col.peak")}</th>
                  <th className="r">{t("col.when")}</th>
                </tr>
              </thead>
              <tbody>
                {jobs.map((job) => (
                  <tr key={job.id}>
                    <td>
                      <a href={href("jobs", job.id)}>
                        <b>#{job.id}</b> {job.workspace}
                      </a>
                    </td>
                    <td>
                      <span className="st">
                        <StatusIcon kind={job.status} label="" />
                        {t(`status.${job.status}`)}
                      </span>
                    </td>
                    <td>{job.user}</td>
                    <td>{job.worker || "–"}</td>
                    <td className="r num">
                      {job.started_at ? duration(job.finished_at - job.started_at) : "–"}
                    </td>
                    <td className="r num">{job.peak_mem_bytes ? bytes(job.peak_mem_bytes) : "–"}</td>
                    <td className="r num muted">{ago(job.finished_at, now)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Box>
    </>
  );
}
