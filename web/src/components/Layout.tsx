import type { ReactNode } from "react";
import type { State } from "../clients/types";
import { type TextKey, t } from "../locales";
import { href } from "../state/route";
import type { ThemeName } from "../theme";
import { Logo } from "./Logo";

const pages: { page: string; label: TextKey; count?: (s: State) => number }[] = [
  { page: "overview", label: "nav.overview" },
  {
    page: "queue",
    label: "nav.queue",
    count: (s) => s.queue.length + s.workers.reduce((n, w) => n + w.running.length, 0),
  },
  { page: "workers", label: "nav.workers", count: (s) => s.workers.length },
  { page: "workspaces", label: "nav.workspaces" },
  { page: "history", label: "nav.history" },
  { page: "users", label: "nav.users" },
  { page: "settings", label: "nav.settings" },
];

interface Props {
  current: string;
  state?: State;
  theme: ThemeName;
  onTheme: (next: ThemeName) => void;
  children: ReactNode;
}

export function Layout({ current, state, theme, onTheme, children }: Props) {
  return (
    <div className="shell">
      <nav className="side" aria-label={t("nav.label")}>
        <a className="brand" href={href("overview")}>
          <Logo />
          {t("app.name")}
        </a>
        <div className="nav">
          {pages.map(({ page, label, count }) => (
            <a key={page} href={href(page)} aria-current={current === page ? "page" : undefined}>
              {t(label)}
              {count && state ? <span className="n">{count(state)}</span> : null}
            </a>
          ))}
        </div>
        <div className="who">
          <span className="muted small">{state?.me.name ?? ""}</span>
          <button
            type="button"
            className="btn sm"
            onClick={() => onTheme(theme === "dark" ? "light" : "dark")}
          >
            {theme === "dark" ? t("theme.toLight") : t("theme.toDark")}
          </button>
        </div>
      </nav>
      <main>{children}</main>
    </div>
  );
}

export function PageHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="ph">
      <h1>{title}</h1>
      {children && <span className="sp">{children}</span>}
    </div>
  );
}

export function Box({
  title,
  right,
  children,
}: {
  title?: ReactNode;
  right?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="box">
      {title !== undefined && (
        <div className="bh">
          <h2>{title}</h2>
          {right && <span className="sp">{right}</span>}
        </div>
      )}
      {children}
    </section>
  );
}

export function Empty({ text }: { text: string }) {
  return <div className="empty muted">{text}</div>;
}

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="alert bad">{error instanceof Error ? error.message : String(error)}</div>;
}
