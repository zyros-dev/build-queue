import { api } from "../clients/api";
import type { State } from "../clients/types";
import { Box, Empty, ErrorNote, PageHead } from "../components/Layout";
import { ago, bytes } from "../lib/format";
import { t } from "../locales";
import { useAction, useWorkspaces } from "../state/queries";

export function Workspaces({ state }: { state: State }) {
  const list = useWorkspaces();
  const drop = useAction(api.dropCache);
  const remove = useAction(api.deleteWorkspace);
  const spaces = list.data ?? [];
  const busy = drop.isPending || remove.isPending;
  return (
    <>
      <PageHead title={t("nav.workspaces")} />
      <p className="note">{t("workspaces.note")}</p>
      <ErrorNote error={list.error ?? drop.error ?? remove.error} />
      <Box>
        {spaces.length === 0 ? (
          <Empty text={t("workspaces.none")} />
        ) : (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  <th>{t("col.workspace")}</th>
                  <th>{t("col.owner")}</th>
                  <th>{t("col.worker")}</th>
                  <th>{t("col.image")}</th>
                  <th className="r">{t("col.builds")}</th>
                  <th className="r">{t("col.peak")}</th>
                  <th className="r">{t("col.lastUsed")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {spaces.map((ws) => {
                  const mine = state.me.admin || ws.owner === state.me.name;
                  return (
                    <tr key={ws.id}>
                      <td>
                        <b>{ws.name}</b>
                        <div className="sub mono">{ws.config.run}</div>
                      </td>
                      <td>{ws.owner}</td>
                      <td>{ws.worker || <span className="muted">{t("workspaces.cold")}</span>}</td>
                      <td className="mono">{ws.config.image}</td>
                      <td className="r num">{ws.builds}</td>
                      <td className="r num">{ws.peak_mem_bytes ? bytes(ws.peak_mem_bytes) : "–"}</td>
                      <td className="r num muted">{ago(ws.last_used_at, state.now)}</td>
                      <td className="r cell">
                        {mine && (
                          <>
                            <button
                              type="button"
                              className="btn sm"
                              disabled={busy || !ws.worker_id}
                              onClick={() =>
                                window.confirm(t("workspaces.confirmClear", { name: ws.name })) &&
                                drop.mutate(ws.name)
                              }
                            >
                              {t("action.clearCache")}
                            </button>{" "}
                            <button
                              type="button"
                              className="btn sm"
                              disabled={busy}
                              onClick={() =>
                                window.confirm(t("workspaces.confirmDelete", { name: ws.name })) &&
                                remove.mutate(ws.name)
                              }
                            >
                              {t("action.delete")}
                            </button>
                          </>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Box>
    </>
  );
}
