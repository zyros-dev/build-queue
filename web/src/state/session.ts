// Things remembered in this browser: the colour scheme and the sign-in token.
import { useCallback, useEffect, useState } from "react";
import { getToken, setToken } from "../clients/http";
import { applyTheme, type ThemeName } from "../theme";

const THEME_KEY = "bq.theme";

function initialTheme(): ThemeName {
  const saved = localStorage.getItem(THEME_KEY);
  if (saved === "light" || saved === "dark") return saved;
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export function useTheme(): [ThemeName, (next: ThemeName) => void] {
  const [theme, setTheme] = useState<ThemeName>(initialTheme);
  useEffect(() => applyTheme(theme), [theme]);
  const choose = useCallback((next: ThemeName) => {
    localStorage.setItem(THEME_KEY, next);
    setTheme(next);
  }, []);
  return [theme, choose];
}

export function useToken(): [string, (token: string) => void] {
  const [token, set] = useState(getToken);
  const save = useCallback((next: string) => {
    setToken(next);
    set(next);
  }, []);
  return [token, save];
}
