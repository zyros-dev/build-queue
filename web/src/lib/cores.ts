// Pure helpers for the core map.
import type { Job } from "../clients/types";

/** For each core, the index of the running build that owns it, or -1 if free. */
export function coreOwners(cores: number, running: Job[]): number[] {
  const owners = new Array<number>(cores).fill(-1);
  running.forEach((job, index) => {
    for (const core of job.cpuset) if (core >= 0 && core < cores) owners[core] = index;
  });
  return owners;
}

/** Cell size class: large squares up to 16 cores, small up to 64, thin rows of 64 beyond. */
export const coreClass = (cores: number): string => (cores > 64 ? "c-s" : cores > 16 ? "c-m" : "");

export const usedCores = (running: Job[]): number => running.reduce((n, job) => n + job.cpuset.length, 0);

export const reservedMemory = (running: Job[], workerMem: number): number =>
  running.reduce((n, job) => n + (job.alone ? workerMem : job.mem_bytes), 0);
