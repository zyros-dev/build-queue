// Tests for the pure helpers. Run with `pnpm test` (Node's built-in runner).
import assert from "node:assert/strict";
import { test } from "node:test";
import type { Job } from "../clients/types";
import { parseRoute } from "../state/route.ts";
import { chartPaths, nearest } from "./chart.ts";
import { coreClass, coreOwners, reservedMemory, usedCores } from "./cores.ts";
import { MAX_SPAN, resolve, zoomIn, zoomOut } from "./range.ts";

const job = (cpuset: number[], extra: Partial<Job> = {}): Job =>
  ({ cpuset, mem_bytes: 100, alone: false, ...extra }) as Job;

test("core owners mark each core with its build", () => {
  assert.deepEqual(coreOwners(6, [job([0, 1]), job([4, 99])]), [0, 0, -1, -1, 1, -1]);
  assert.equal(usedCores([job([0, 1]), job([4])]), 3);
});

test("core cells shrink as machines grow", () => {
  assert.equal(coreClass(8), "");
  assert.equal(coreClass(64), "c-m");
  assert.equal(coreClass(256), "c-s");
});

test("a build running alone reserves the whole machine", () => {
  assert.equal(reservedMemory([job([0]), job([1], { alone: true })], 1000), 1100);
});

test("a sliding range moves in steps", () => {
  const a = resolve({ last: 3600 }, 1_000_003);
  const b = resolve({ last: 3600 }, 1_000_005);
  assert.deepEqual(a, b);
  assert.equal(a.to - a.from, 3600);
  assert.deepEqual(resolve({ from: 5, to: 9 }, 100), { from: 5, to: 9 });
});

test("zooming in never goes below a minute and out never past two weeks", () => {
  const tiny = zoomIn(1000, 1004);
  assert.ok("from" in tiny && tiny.to - tiny.from === 60);
  assert.deepEqual(zoomOut({ last: MAX_SPAN }, 2_000_000), { last: MAX_SPAN });
  assert.deepEqual(zoomOut({ last: 3600 }, 2_000_000), { last: 7200 });
  const past = zoomOut({ from: 1_000_000, to: 1_003_600 }, 2_000_000);
  assert.ok("from" in past && past.to - past.from === 7200);
});

test("chart paths break where data is missing", () => {
  const points = [
    { ts: 0, value: 1 },
    { ts: 10, value: 2 },
    { ts: 500, value: 1 },
  ];
  const { line, area } = chartPaths(points, 0, 600, 2, 30);
  assert.equal(line.split("M").length - 1, 2);
  assert.equal(area.split("Z").length - 1, 2);
  assert.equal(chartPaths([], 0, 600, 2, 30).line, "");
  assert.deepEqual(nearest(points, 400), { ts: 500, value: 1 });
});

test("routes come from the address bar", () => {
  assert.deepEqual(parseRoute(""), { page: "overview", arg: "" });
  assert.deepEqual(parseRoute("#/workers/3"), { page: "workers", arg: "3" });
});
