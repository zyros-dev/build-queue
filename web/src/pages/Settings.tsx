import { type FormEvent, useEffect, useState } from "react";
import { api } from "../clients/api";
import type { Settings as SettingsData, State } from "../clients/types";
import { Box, ErrorNote, PageHead } from "../components/Layout";
import { type TextKey, t } from "../locales";
import { useAction, useSettings } from "../state/queries";
import { href } from "../state/route";
import type { ThemeName } from "../theme";

type NumberField = "memory_margin_pct" | "starve_limit" | "cache_expiry_days" | "default_cpus";

const fields: { key: NumberField; label: TextKey; help: TextKey }[] = [
  { key: "memory_margin_pct", label: "settings.margin", help: "settings.marginHelp" },
  { key: "default_cpus", label: "settings.cpus", help: "settings.cpusHelp" },
  { key: "starve_limit", label: "settings.starve", help: "settings.starveHelp" },
  { key: "cache_expiry_days", label: "settings.expiry", help: "settings.expiryHelp" },
];

interface Props {
  state: State;
  theme: ThemeName;
  onTheme: (next: ThemeName) => void;
  onSignOut: () => void;
}

export function Settings({ state, theme, onTheme, onSignOut }: Props) {
  const saved = useSettings();
  const save = useAction(api.saveSettings);
  const [draft, setDraft] = useState<SettingsData | null>(null);
  useEffect(() => {
    if (saved.data) setDraft(saved.data);
  }, [saved.data]);
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (draft) save.mutate(draft);
  };
  const locked = !state.me.admin;
  return (
    <>
      <PageHead title={t("nav.settings")} />
      <ErrorNote error={saved.error ?? save.error} />
      {draft && (
        <Box title={t("settings.rules")}>
          <form onSubmit={submit}>
            {fields.map(({ key, label, help }) => (
              <div className="f" key={key}>
                <label htmlFor={key}>
                  <b>{t(label)}</b>
                  <span className="muted small">{t(help)}</span>
                </label>
                <input
                  id={key}
                  type="number"
                  min={key === "default_cpus" ? 1 : 0}
                  disabled={locked}
                  value={draft[key]}
                  onChange={(e) => setDraft({ ...draft, [key]: Number(e.target.value) })}
                />
              </div>
            ))}
            <div className="f">
              <label htmlFor="public_url">
                <b>{t("settings.url")}</b>
                <span className="muted small">{t("settings.urlHelp")}</span>
              </label>
              <input
                id="public_url"
                placeholder={window.location.origin}
                disabled={locked}
                value={draft.public_url}
                onChange={(e) => setDraft({ ...draft, public_url: e.target.value })}
              />
            </div>
            {!locked && (
              <div className="f">
                <span className="muted small">{save.isSuccess ? t("settings.saved") : ""}</span>
                <span className="acts end">
                  <button type="submit" className="btn go" disabled={save.isPending}>
                    {t("action.save")}
                  </button>
                </span>
              </div>
            )}
          </form>
        </Box>
      )}
      <Box title={t("settings.thisBrowser")}>
        <div className="f">
          <label htmlFor="theme">
            <b>{t("settings.theme")}</b>
          </label>
          <select id="theme" value={theme} onChange={(e) => onTheme(e.target.value as ThemeName)}>
            <option value="light">{t("theme.light")}</option>
            <option value="dark">{t("theme.dark")}</option>
          </select>
        </div>
        <div className="f">
          <span>
            <b>{t("settings.access")}</b>
            <span className="muted small block">
              {state.shared ? t("settings.accessShared") : t("settings.accessLocal")}
            </span>
          </span>
          <span className="acts end">
            <a className="btn" href={href("users")}>
              {t("settings.manageUsers")}
            </a>
            {state.shared && (
              <button type="button" className="btn" onClick={onSignOut}>
                {t("action.signOut")}
              </button>
            )}
          </span>
        </div>
      </Box>
    </>
  );
}
