// Debounces edits into one save per key and pause, and runs every save in
// order so an older request can never overwrite a newer value.

type Job = () => unknown;

let timer: ReturnType<typeof setTimeout> | undefined;
const jobs = new Map<string, Job>();
let chain: Promise<unknown> = Promise.resolve();

/** Queues a save; a newer job for the same key replaces the pending one. */
export function queueSave(key: string, job: Job, delay = 300) {
  jobs.set(key, job);
  clearTimeout(timer);
  timer = setTimeout(flushSaves, delay);
}

/** Starts all pending saves now and resolves when every save is done. */
export function flushSaves(): Promise<unknown> {
  clearTimeout(timer);
  for (const job of jobs.values()) chain = chain.then(job).catch(() => {});
  jobs.clear();
  return chain;
}

/** Runs a job right away, after the saves already queued. */
export function runSave<T>(job: () => Promise<T>): Promise<T> {
  flushSaves();
  const result = chain.then(job);
  chain = result.catch(() => {});
  return result;
}
