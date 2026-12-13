// All server state lives here, in TanStack Query. Pages read it through these
// hooks and change it through the mutation helper; they never call fetch.
import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../clients/api";
import type { Job } from "../clients/types";

const LIVE = 2000;

export const useLiveState = () =>
  useQuery({ queryKey: ["state"], queryFn: api.state, refetchInterval: LIVE });

export const useHistory = (limit: number) =>
  useQuery({ queryKey: ["history", limit], queryFn: () => api.history(limit), refetchInterval: 5000 });

const done = (job?: Job): boolean => !!job && job.status !== "queued" && job.status !== "running";

export const useJob = (id: number) =>
  useQuery({
    queryKey: ["job", id],
    queryFn: () => api.job(id),
    refetchInterval: (query) => (done(query.state.data?.job) ? false : LIVE),
  });

export const useWorkspaces = () =>
  useQuery({ queryKey: ["workspaces"], queryFn: api.workspaces, refetchInterval: 10000 });

export const useUsers = () => useQuery({ queryKey: ["users"], queryFn: api.users });

export const useSettings = () => useQuery({ queryKey: ["settings"], queryFn: api.settings });

export const useMetrics = (workerId: number, from: number, to: number, live: boolean) =>
  useQuery({
    queryKey: ["metrics", workerId, from, to],
    queryFn: () => api.metrics(workerId, from, to, 400),
    enabled: workerId > 0,
    placeholderData: (previous) => previous,
    refetchInterval: live ? false : undefined,
  });

const refreshAll = (client: QueryClient) => client.invalidateQueries();

/** Runs a change on the server, then refreshes everything shown. */
export function useAction<Input, Output>(action: (input: Input) => Promise<Output>) {
  const client = useQueryClient();
  return useMutation({ mutationFn: action, onSuccess: () => refreshAll(client) });
}
