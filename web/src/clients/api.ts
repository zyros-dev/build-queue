// One function per server endpoint. No state is kept here.
import { json, request } from "./http";
import type { Job, Metrics, NewUser, Settings, State, User, Worker, WorkerInput, Workspace } from "./types";

export const api = {
  info: () => json<{ shared: boolean }>("GET", "/info"),
  state: () => json<State>("GET", "/state"),

  history: (limit: number) => json<Job[]>("GET", `/jobs?limit=${limit}`),
  job: (id: number) => json<{ job: Job; has_artifacts: boolean }>("GET", `/jobs/${id}`),
  cancelJob: (id: number) => json<Job>("DELETE", `/jobs/${id}`),

  /** Streams a build's output, calling onText for each piece, until the build ends. */
  async followLogs(id: number, onText: (text: string) => void, signal: AbortSignal): Promise<void> {
    const res = await request("GET", `/jobs/${id}/logs?follow=1`, undefined, signal);
    const reader = res.body?.getReader();
    if (!reader) return;
    const decoder = new TextDecoder();
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return;
      onText(decoder.decode(value, { stream: true }));
    }
  },

  async artifacts(id: number): Promise<Blob> {
    return (await request("GET", `/jobs/${id}/artifacts`)).blob();
  },

  workspaces: () => json<Workspace[]>("GET", "/workspaces"),
  dropCache: (name: string) => json<unknown>("DELETE", `/workspaces/${encodeURIComponent(name)}/cache`),
  deleteWorkspace: (name: string) => json<unknown>("DELETE", `/workspaces/${encodeURIComponent(name)}`),

  addWorker: (input: WorkerInput) => json<Worker>("POST", "/workers", input),
  updateWorker: (id: number, input: Pick<WorkerInput, "gpu" | "disk_budget_bytes">) =>
    json<Worker>("PATCH", `/workers/${id}`, input),
  deleteWorker: (id: number) => json<unknown>("DELETE", `/workers/${id}`),
  metrics: (id: number, from: number, to: number, points: number) =>
    json<Metrics>("GET", `/workers/${id}/metrics?from=${from}&to=${to}&points=${points}`),

  users: () => json<User[]>("GET", "/users"),
  addUser: (name: string, admin: boolean) => json<NewUser>("POST", "/users", { name, admin }),
  resetToken: (id: number) => json<NewUser>("POST", `/users/${id}/token`),
  deleteUser: (id: number) => json<unknown>("DELETE", `/users/${id}`),

  settings: () => json<Settings>("GET", "/settings"),
  saveSettings: (settings: Settings) => json<Settings>("PUT", "/settings", settings),
};
