import { describe, expect, it } from "vitest";
import { jobHub } from "./jobs";

describe("jobHub eviction", () => {
  it("evicts oldest finished/errored jobs with zero listeners once exceeding the cap", () => {
    const prefix = `evict-test-${Date.now()}-`;
    for (let i = 0; i < 60; i++) {
      const id = `${prefix}${i}`;
      jobHub.reset(id);
      jobHub.dispatch(id, { kind: "output", chunk: `out-${i}` });
      jobHub.dispatch(id, { kind: "done", error: i % 2 === 0 ? undefined : "boom" });
    }

    // Oldest finished entries with no listeners should have been evicted.
    expect(jobHub.snapshot(`${prefix}0`).output).toBe("");
    expect(jobHub.snapshot(`${prefix}0`).status).toBe("running");

    // Newest entries remain intact.
    expect(jobHub.snapshot(`${prefix}59`).output).toBe("out-59");
    expect(jobHub.snapshot(`${prefix}59`).status).toBe("error");
  });

  it("does not evict finished jobs that still have listeners or running jobs", () => {
    const prefix = `keep-test-${Date.now()}-`;
    const listenedId = `${prefix}listened`;
    const runningId = `${prefix}running`;

    jobHub.reset(listenedId);
    const unsubscribe = jobHub.subscribe(listenedId, () => {});
    jobHub.dispatch(listenedId, { kind: "output", chunk: "kept" });
    jobHub.dispatch(listenedId, { kind: "done" });

    jobHub.reset(runningId);
    jobHub.dispatch(runningId, { kind: "output", chunk: "still-running" });

    for (let i = 0; i < 60; i++) {
      const id = `${prefix}${i}`;
      jobHub.reset(id);
      jobHub.dispatch(id, { kind: "output", chunk: `out-${i}` });
      jobHub.dispatch(id, { kind: "done" });
    }

    expect(jobHub.snapshot(listenedId).output).toBe("kept");
    expect(jobHub.snapshot(runningId).output).toBe("still-running");

    unsubscribe();
  });
});
