// The current page, read from the address bar's #/page/arg.
import { useSyncExternalStore } from "react";

export interface Route {
  page: string;
  arg: string;
}

const subscribe = (notify: () => void): (() => void) => {
  window.addEventListener("hashchange", notify);
  return () => window.removeEventListener("hashchange", notify);
};

/** Pure: turns "#/workers/3" into { page: "workers", arg: "3" }. */
export function parseRoute(hash: string): Route {
  const [page = "", arg = ""] = hash.replace(/^#\/?/, "").split("/");
  return { page: page || "overview", arg };
}

export function useRoute(): Route {
  const hash = useSyncExternalStore(subscribe, () => window.location.hash);
  return parseRoute(hash);
}

export const href = (page: string, arg?: string | number): string =>
  `#/${page}${arg === undefined ? "" : `/${arg}`}`;
