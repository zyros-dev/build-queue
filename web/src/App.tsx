import { ApiError } from "./clients/http";
import { ErrorNote, Layout, PageHead } from "./components/Layout";
import { t } from "./locales";
import { History } from "./pages/History";
import { JobPage } from "./pages/JobPage";
import { Login } from "./pages/Login";
import { Overview } from "./pages/Overview";
import { Queue } from "./pages/Queue";
import { Settings } from "./pages/Settings";
import { Users } from "./pages/Users";
import { Workers } from "./pages/Workers";
import { Workspaces } from "./pages/Workspaces";
import { useLiveState } from "./state/queries";
import { useRoute } from "./state/route";
import { useTheme, useToken } from "./state/session";

export function App() {
  const [theme, setTheme] = useTheme();
  const [token, setToken] = useToken();
  const route = useRoute();
  const live = useLiveState();
  const state = live.data;

  const unauthorized = live.error instanceof ApiError && live.error.status === 401;
  if (unauthorized)
    return (
      <Login
        failed={token !== ""}
        onToken={(next) => {
          setToken(next);
          void live.refetch();
        }}
      />
    );

  const nav = route.page === "jobs" ? "queue" : route.page;
  const page = () => {
    if (!state) return <PageHead title={t("app.loading")} />;
    switch (route.page) {
      case "overview":
        return <Overview state={state} />;
      case "queue":
        return <Queue state={state} />;
      case "workers":
        return <Workers state={state} selected={route.arg} />;
      case "workspaces":
        return <Workspaces state={state} />;
      case "history":
        return <History now={state.now} />;
      case "users":
        return <Users state={state} />;
      case "settings":
        return (
          <Settings
            state={state}
            theme={theme}
            onTheme={setTheme}
            onSignOut={() => {
              setToken("");
              void live.refetch();
            }}
          />
        );
      case "jobs":
        return <JobPage id={Number(route.arg)} state={state} />;
      default:
        return <PageHead title={t("app.notFound")} />;
    }
  };
  return (
    <Layout current={nav} state={state} theme={theme} onTheme={setTheme}>
      {!unauthorized && <ErrorNote error={live.error} />}
      {page()}
    </Layout>
  );
}
