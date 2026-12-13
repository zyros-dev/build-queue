import { type FormEvent, useState } from "react";
import { Logo } from "../components/Logo";
import { t } from "../locales";

export function Login({ onToken, failed }: { onToken: (token: string) => void; failed: boolean }) {
  const [value, setValue] = useState("");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    onToken(value.trim());
  };
  return (
    <form className="login" onSubmit={submit}>
      <div className="brand plain">
        <Logo size={28} />
        {t("app.name")}
      </div>
      <p className="note">{t("login.note")}</p>
      {failed && <div className="alert bad">{t("login.failed")}</div>}
      <label htmlFor="token">
        <b>{t("login.token")}</b>
      </label>
      <input
        id="token"
        type="password"
        autoComplete="off"
        placeholder="bq_…"
        value={value}
        onChange={(e) => setValue(e.target.value)}
      />
      <button type="submit" className="btn go">
        {t("login.submit")}
      </button>
    </form>
  );
}
