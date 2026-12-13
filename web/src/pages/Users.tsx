import { type FormEvent, useState } from "react";
import { api } from "../clients/api";
import type { NewUser, State } from "../clients/types";
import { Box, ErrorNote, PageHead } from "../components/Layout";
import { ago } from "../lib/format";
import { t } from "../locales";
import { useAction, useUsers } from "../state/queries";

function Guide({ created }: { created: NewUser }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await navigator.clipboard.writeText(created.guide);
    setCopied(true);
  };
  return (
    <Box
      title={t("users.guideFor", { name: created.user.name })}
      right={
        <button type="button" className="btn sm" onClick={copy}>
          {copied ? t("action.copied") : t("action.copy")}
        </button>
      }
    >
      <div className="alert">{t("users.tokenOnce")}</div>
      <pre className="md">{created.guide}</pre>
    </Box>
  );
}

export function Users({ state }: { state: State }) {
  const list = useUsers();
  const [created, setCreated] = useState<NewUser | null>(null);
  const [name, setName] = useState("");
  const [admin, setAdmin] = useState(false);
  const add = useAction((input: { name: string; admin: boolean }) => api.addUser(input.name, input.admin));
  const reset = useAction(api.resetToken);
  const remove = useAction(api.deleteUser);
  const submit = (event: FormEvent) => {
    event.preventDefault();
    add.mutate(
      { name, admin },
      {
        onSuccess: (out) => {
          setCreated(out);
          setName("");
        },
      },
    );
  };
  return (
    <>
      <PageHead title={t("nav.users")} />
      <p className="note">{state.shared ? t("users.noteShared") : t("users.noteLocal")}</p>
      <ErrorNote error={list.error ?? add.error ?? reset.error ?? remove.error} />
      {created && <Guide key={created.token} created={created} />}
      <Box>
        <div className="scroll">
          <table>
            <thead>
              <tr>
                <th>{t("col.user")}</th>
                <th>{t("col.role")}</th>
                <th>{t("col.token")}</th>
                <th className="r">{t("col.lastUsed")}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {(list.data ?? []).map((user) => (
                <tr key={user.id}>
                  <td>
                    <b>{user.name}</b>
                    {user.id === state.me.id && <span className="muted"> {t("users.you")}</span>}
                  </td>
                  <td>{user.admin ? t("users.admin") : t("users.member")}</td>
                  <td className="mono">{user.token_hint}</td>
                  <td className="r num muted">{ago(user.last_used_at, state.now)}</td>
                  <td className="r cell">
                    {(state.me.admin || user.id === state.me.id) && (
                      <button
                        type="button"
                        className="btn sm"
                        disabled={reset.isPending}
                        onClick={() =>
                          window.confirm(t("users.confirmReset", { name: user.name })) &&
                          reset.mutate(user.id, { onSuccess: setCreated })
                        }
                      >
                        {t("users.newToken")}
                      </button>
                    )}{" "}
                    {state.me.admin && user.id !== state.me.id && (
                      <button
                        type="button"
                        className="btn sm"
                        disabled={remove.isPending}
                        onClick={() =>
                          window.confirm(t("users.confirmRemove", { name: user.name })) &&
                          remove.mutate(user.id)
                        }
                      >
                        {t("action.remove")}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Box>
      {state.me.admin && (
        <Box title={t("users.add")}>
          <form onSubmit={submit}>
            <div className="f">
              <label htmlFor="u-name">
                <b>{t("users.nameLabel")}</b>
                <span className="muted small">{t("users.nameHelp")}</span>
              </label>
              <input id="u-name" required value={name} onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="f">
              <label htmlFor="u-role">
                <b>{t("col.role")}</b>
                <span className="muted small">{t("users.roleHelp")}</span>
              </label>
              <select
                id="u-role"
                value={admin ? "admin" : "member"}
                onChange={(e) => setAdmin(e.target.value === "admin")}
              >
                <option value="member">{t("users.member")}</option>
                <option value="admin">{t("users.admin")}</option>
              </select>
            </div>
            <div className="f">
              <span />
              <span className="acts end">
                <button type="submit" className="btn go" disabled={add.isPending}>
                  {t("users.add")}
                </button>
              </span>
            </div>
          </form>
        </Box>
      )}
    </>
  );
}
