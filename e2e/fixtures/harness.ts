import { type ChildProcess, spawn } from 'node:child_process';
import { once } from 'node:events';
import { dirname, join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { type TestInfo, test as base, expect } from '@playwright/test';
import { PROFILE_DIR, recordIdleRss } from './profile';

export const REPO = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
export const BINARY = join(REPO, 'e2e', '.bin', 'schulkern-e2e');

/** Per-project options (playwright.config.ts). */
export interface HarnessOptions {
  /** Value of SCHULKERN_FEATURES for the test's server. */
  features: string;
  /** Whether shot() stores gallery screenshots in this project. */
  gallery: boolean;
}

/** What GET /stats of the control listener returns. */
export interface Stats {
  connections: number;
  streams: number;
  subscribers: number;
  goroutines: number;
  /** Resident memory of the server process. */
  rss_bytes: number;
}

/** The test's own server: a schulkern-e2e process on its own database clone (AGENTS.md §6.8). */
export interface Server {
  /** Origin of the app, e.g. http://127.0.0.1:41873 (also the test's baseURL). */
  readonly url: string;
  /** Name of the database clone. */
  readonly database: string;
  /** The server's clock. It stands still until a test moves it; follow a move with quiesce(). */
  readonly clock: {
    now(): Promise<Date>;
    set(instant: Date | string): Promise<Date>;
    /** A Go duration: "90m", "36h". */
    advance(duration: string): Promise<Date>;
  };
  /** Returns when due jobs have run and the outbox is drained. */
  quiesce(): Promise<void>;
  stats(): Promise<Stats>;
  /**
   * Hands a message to the mail transport of the test build, the one the app's mailer uses from
   * slice K2 on. It tags every recipient with this server's database (fixtures/mail.ts). For tests
   * of the mail fixture itself; a journey lets the app send its mail.
   */
  sendMail(message: { to: string[]; subject: string; text: string; from?: string }): Promise<void>;
}

interface Ready {
  url: string;
  control: string;
  token: string;
  database: string;
}

/** How long a server may take to exit after POST /shutdown before it is killed. */
const EXIT_PATIENCE_MS = 15_000;

const running = (child: ChildProcess) => child.exitCode === null && child.signalCode === null;

async function start(features: string): Promise<{ child: ChildProcess; ready: Ready; log: string[] }> {
  const child = spawn(BINARY, [], {
    env: {
      ...process.env,
      SCHULKERN_ENV: 'development',
      SCHULKERN_FEATURES: features,
      ...(PROFILE_DIR ? { SCHULKERN_E2E_PROFILE_DIR: PROFILE_DIR + '/pprof' } : {}),
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  const log: string[] = [];
  createInterface({ input: child.stderr! }).on('line', (line) => log.push(line));

  try {
    const lines = createInterface({ input: child.stdout! });
    const firstLine = once(lines, 'line').then(([line]) => line as string);
    const exited = once(child, 'exit').then(([code]) => {
      throw new Error(`schulkern-e2e exited with code ${code} before it was ready:\n${log.join('\n')}`);
    });
    const ready = JSON.parse(await Promise.race([firstLine, exited])) as Ready;
    return { child, ready, log };
  } catch (error) {
    if (running(child)) child.kill('SIGKILL');
    throw error;
  }
}

/** Starts one schulkern-e2e process; close() checks that it is at rest, stops it and judges its exit. */
async function launch(features: string, testInfo: TestInfo): Promise<{ server: Server; close(): Promise<void> }> {
  const { child, ready, log } = await start(features);

  const control = async (method: string, path: string, body?: unknown): Promise<Response> => {
    const response = await fetch(ready.control + path, {
      method,
      headers: { Authorization: `Bearer ${ready.token}` },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!response.ok) throw new Error(`control ${method} ${path}: ${response.status} ${await response.text()}`);
    return response;
  };
  const clockAnswer = async (response: Response) => new Date(((await response.json()) as { now: string }).now);
  const stats = async () => (await (await control('GET', '/stats')).json()) as Stats;

  let baseline: Stats;
  try {
    // Taken before the test touches the server; the leak check compares against it. The first call
    // only opens the control connection (a kept-alive connection holds one goroutine more than a
    // new one), the second one measures.
    await stats();
    baseline = await stats();
  } catch (error) {
    if (running(child)) child.kill('SIGKILL');
    throw error;
  }
  recordIdleRss(ready.database, baseline.rss_bytes);

  const server: Server = {
    url: ready.url,
    database: ready.database,
    clock: {
      now: async () => clockAnswer(await control('GET', '/clock')),
      set: async (instant) => clockAnswer(await control('POST', '/clock', { set: new Date(instant).toISOString() })),
      advance: async (duration) => clockAnswer(await control('POST', '/clock', { advance: duration })),
    },
    quiesce: async () => void (await control('POST', '/quiesce')),
    stats,
    sendMail: async (message) =>
      void (await control('POST', '/mail', { from: 'schule@demo.schulkern.test', ...message })),
  };

  // Asks the server to stop and returns its exit code. Whatever goes wrong (a hanging shutdown, a
  // dead control listener): no process outlives its test. A killed server cannot drop its clone;
  // the next run's sweep does (global-setup.ts).
  const stop = async (): Promise<number | null> => {
    try {
      const exit = once(child, 'exit', { signal: AbortSignal.timeout(EXIT_PATIENCE_MS) });
      await control('POST', '/shutdown');
      const [code] = (await exit) as [number | null];
      return code;
    } finally {
      if (running(child)) child.kill('SIGKILL');
    }
  };

  const close = async () => {
    // Leak check (AGENTS.md §6.6). The browser context is closed by now (it depends on baseURL,
    // which depends on the server fixture), so the server must come back to rest: no connection,
    // stream or subscriber, and no goroutine more than before the test.
    const leak = await expect
      .poll(async () => {
        const now = await stats();
        return {
          connections: now.connections,
          streams: now.streams,
          subscribers: now.subscribers,
          goroutinesOverBaseline: Math.max(0, now.goroutines - baseline.goroutines),
        };
      }, 'the server is not back at rest after the test')
      .toEqual({ connections: 0, streams: 0, subscribers: 0, goroutinesOverBaseline: 0 })
      .then(
        () => undefined,
        (error: unknown) => error ?? new Error('the leak check failed'),
      );
    const code = await stop();

    // The server is built with the race detector (AGENTS.md §10); its report goes to stderr.
    const race = log.some((line) => line.includes('WARNING: DATA RACE'));
    if (race || leak || code !== 0 || testInfo.status !== testInfo.expectedStatus) {
      await testInfo.attach('server-log', { body: log.join('\n'), contentType: 'text/plain' });
    }
    expect(race, 'the race detector reported a data race in the server (see the attached server-log)').toBe(false);
    if (leak) throw leak;
    expect(code, 'schulkern-e2e must exit cleanly (it drops its database clone on the way out)').toBe(0);
  };
  return { server, close };
}

export const test = base.extend<HarnessOptions & { server: Server; launch: () => Promise<Server> }>({
  features: ['', { option: true }],
  gallery: [false, { option: true }],

  server: async ({ features }, use, testInfo) => {
    const { server, close } = await launch(features, testInfo);
    try {
      await use(server);
    } finally {
      await close();
    }
  },

  // A further server of the same kind for tests that need two (isolation, restarts). Each has its
  // own clone and clock and goes through the same leak check and shutdown as the test's server.
  launch: async ({ features }, use, testInfo) => {
    const extra: { close(): Promise<void> }[] = [];
    try {
      await use(async () => {
        const started = await launch(features, testInfo);
        extra.push(started);
        return started.server;
      });
    } finally {
      // Every one is closed, also when an earlier close fails; the first failure fails the test.
      const closed = await Promise.allSettled(extra.map((started) => started.close()));
      const failure = closed.find((result) => result.status === 'rejected');
      expect(failure?.reason, 'a further server of the test did not close cleanly').toBeUndefined();
    }
  },

  // Every page and request of the test goes to the test's own server.
  baseURL: async ({ server }, use) => {
    await use(server.url);
  },
});

export { expect };
