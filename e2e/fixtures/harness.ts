import { type ChildProcess, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { type TestInfo, test as base, expect } from '@playwright/test';
import { PROFILE_DIR, recordIdleRss } from './profile';
import { type SmtpStub, startSmtpStub } from './smtp';

export const REPO = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
/**
 * The test build. ci/profile.sh names a path of its own (SCHULKERN_E2E_BINARY): its build has no
 * race detector and must never be the binary a gate run next to it tests.
 */
export const BINARY = process.env['SCHULKERN_E2E_BINARY'] || join(REPO, 'e2e', '.bin', 'schulkern-e2e');

/** The public demo's mail domain (SCHULKERN_DEMO_MAIL_DOMAIN) of the demo specs (UJ-13.S12). */
export const DEMO_MAIL_DOMAIN = 'demo.schulkern.test';

/**
 * The mail domains the demo specs start demo servers with ('' for none). The global setup builds the
 * demo template of each before the tests (`schulkern-e2e demo-templates`), so a demo server only
 * clones it; a demo server with another domain builds its template on its first start.
 */
export const DEMO_MAIL_DOMAINS = ['', DEMO_MAIL_DOMAIN];

/**
 * Where every server's output is kept for the log scanner (gate "log-scan", ci/scan-logs.mjs: no
 * token, address, name or body in a log, AGENTS.md §5). Set by ci/gates-inner.sh.
 */
const SERVER_LOG_DIR = process.env['SCHULKERN_SERVER_LOG_DIR'] ?? '';
let serverLogs = 0;

/** Keeps a server's output for the log scanner. */
function keepLog(log: readonly string[], database: string): void {
  if (!SERVER_LOG_DIR) return;
  mkdirSync(SERVER_LOG_DIR, { recursive: true });
  serverLogs += 1;
  writeFileSync(join(SERVER_LOG_DIR, `${process.pid}-${serverLogs}-${database}.log`), `${log.join('\n')}\n`);
}

/** Per-project options (playwright.config.ts). */
export interface HarnessOptions {
  /** Value of SCHULKERN_FEATURES for the test's server. */
  features: string;
  /** Whether shot() stores gallery screenshots in this project. */
  gallery: boolean;
  /**
   * The environment the test build wires (SCHULKERN_E2E_ENV): '' is development; 'production' shows
   * what a school's installation shows (UJ-13.E4). Set per test with test.use().
   */
  env: '' | 'test' | 'production';
  /** A demo instance (SCHULKERN_DEMO=1, UJ-13.S11): its database is a clone of the demo template of its mail domain. */
  demo: boolean;
  /** SCHULKERN_DEMO_VIDEOS_URL of a demo instance; '' for none. */
  videosUrl: string;
  /**
   * SCHULKERN_DEMO_MAIL_DOMAIN of the public demo (UJ-13.S12): every persona has its role address
   * there, and an address of another domain is refused; '' for none.
   */
  mailDomain: string;
  /**
   * Whether the server clones the run's session template (AGENTS.md §6.8 Sessions): the fixture
   * template plus the staff sessions the setup project signed in for real (setup/sessions.setup.ts),
   * which a test takes with useSession() (login.ts). The auth journeys set it to false: their staff
   * have no second factor yet and sign in inside the test.
   */
  sessions: boolean;
  /** Only the setup project: keep the server's clone as the run's session template. */
  saveSessions: boolean;
  /**
   * A school before its first roster sync (UJ-13.S1, SCHULKERN_E2E_FRESH=1): the clone keeps the
   * school, its year and its staff with their sessions; students, guardians and classes are removed.
   */
  fresh: boolean;
  /**
   * A school year whose last epoch is not created yet (UJ-17.S28, SCHULKERN_E2E_WITHOUT_LAST_EPOCH=1):
   * the clone loses the seed's Epoch 5, which has no offerings.
   */
  withoutLastEpoch: boolean;
  /**
   * Seed addresses the server's mail server refuses with 550 (a hard bounce, UJ-17.S16): the server
   * then sends through a local SMTP server of the test (fixtures/smtp.ts), which hands every other
   * message on to Mailpit. Empty: straight to Mailpit.
   */
  refuseMail: readonly string[];
  /** SCHULKERN_COMMUNE_MAIL: whether the server sends emails to the communes (UJ-19.S57). */
  communeMail: boolean;
  /**
   * The name the server is reached by: '' for its address 127.0.0.1, 'localhost' for the passkeys
   * (SCHULKERN_E2E_HOST): a browser makes none for an IP address. The stored sessions belong to the
   * address, so such a test signs in itself.
   */
  host: '' | 'localhost';
  /** Leo's health data is sealed with a field key the server does not have (feature health, UJ-06.E7); 'given-up': and the operator gave it up (UJ-06.E62). */
  lostFieldKey: boolean | 'given-up';
}

/** What a test asks of its server besides the features. */
export type ServerOptions = Pick<
  HarnessOptions,
  | 'env'
  | 'demo'
  | 'videosUrl'
  | 'mailDomain'
  | 'sessions'
  | 'saveSessions'
  | 'fresh'
  | 'withoutLastEpoch'
  | 'refuseMail'
  | 'communeMail'
  | 'host'
  | 'lostFieldKey'
>;

const NO_OPTIONS: ServerOptions = {
  env: '',
  demo: false,
  videosUrl: '',
  mailDomain: '',
  sessions: false,
  saveSessions: false,
  fresh: false,
  withoutLastEpoch: false,
  refuseMail: [],
  communeMail: false,
  host: '',
  lostFieldKey: false,
};

/**
 * Whether the server of the running test has the lunch on. Its template holds the kitchen and finance signed in too; without the lunch they
 * have never signed in (LUNCH_SESSIONS, login.ts). A worker runs one test at a time, and a test's servers have the same features.
 */
let lunch = false;

/**
 * The run's session template and the field key all its servers share, so the TOTP secrets sealed
 * in the template open (fixtures/global-setup.ts sets both; no key is ever in the repository).
 */
export function sessionTemplate(): string {
  const name = process.env[lunch ? 'SCHULKERN_E2E_LUNCH_TEMPLATE' : 'SCHULKERN_E2E_SESSION_TEMPLATE'];
  if (!name) throw new Error('No session template: fixtures/global-setup.ts did not run.');
  return name;
}
/** Where the setup project keeps the storageState of each signed-in persona: one folder per run. */
export const sessionDirOf = (template: string) => join(REPO, 'e2e', '.auth', template);
export const sessionDir = () => sessionDirOf(sessionTemplate());

function sessionEnv(features: string, options: ServerOptions): Record<string, string> {
  lunch = features.split(',').includes('meals');
  if (options.saveSessions) return { SCHULKERN_E2E_SAVE_AS: sessionTemplate() };
  if (options.sessions) return { SCHULKERN_E2E_TEMPLATE: sessionTemplate() };
  return {};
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
  /**
   * The instant the fixtures begin at and the clock stands at when the test starts: Monday,
   * 11 January 2027, 08:00 in Zurich (testfx.FixtureStart in Go, read from the server). Never the
   * real time, so a test sees the same day on every run.
   */
  readonly start: Date;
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
  /** From now on the server takes every connection and answers nothing, as behind a network that hangs; the returned function lets it go on. */
  hang(): () => void;
  /** Changes one byte of an entry of the access log in the database, as only the owner of its schema can (UJ-06.E2). */
  changeLogEntry(entry: number): Promise<void>;
  /** Releases the school year in preparation, without its children (until slice 11A.2d builds the button). */
  releaseYear(): Promise<void>;
  /**
   * The bearer token of the feedback routes of this server (GET /feedback/export, POST
   * /feedback/{number}/close), as an AI session has it (SCHULKERN_FEEDBACK_TOKEN).
   */
  readonly feedbackToken: string;
  /**
   * Hands a message to the mail transport of the test build, the one the app's mailer uses from
   * slice K2 on. It tags every recipient with this server's database (fixtures/mail.ts). For tests
   * of the mail fixture itself; a journey lets the app send its mail.
   */
  sendMail(message: { to: string[]; subject: string; text: string; from?: string }): Promise<void>;
  /** The disk loses every stored file: what needs one from now on fails (UJ-02.E97). */
  loseFiles(): void;
  /**
   * The local Google and Microsoft of this server (slice 1C.4, internal/testfx/oidctest): who signs in
   * there from now on. Microsoft has the school's tenant tid-school and a foreign one, tid-other.
   */
  readonly oauth: {
    identity(provider: 'GOOGLE' | 'MICROSOFT', who: OAuthIdentity): Promise<void>;
  };
}

/** An account at a local provider. */
export interface OAuthIdentity {
  /** The provider's stable ID of the account. */
  sub: string;
  email: string;
  /** Google's claim; left out when undefined. */
  email_verified?: boolean;
  /** The Microsoft tenant (default tid-school). */
  tenant?: string;
}

interface Ready {
  url: string;
  control: string;
  token: string;
  database: string;
  /** RFC 3339: the instant the server's clock stands at. */
  start: string;
  feedback_token: string;
  /** The directory of the stored files. */
  blobs: string;
}

/** How long a server may take to exit after POST /shutdown before it is killed. */
const EXIT_PATIENCE_MS = 15_000;

const running = (child: ChildProcess) => child.exitCode === null && child.signalCode === null;

/** How a process ended: "code 2" or "signal SIGKILL". */
export const describeExit = (code: number | null, signal: NodeJS.Signals | null) =>
  signal ? `signal ${signal}` : `code ${code}`;

/**
 * What in a server's output (stderr) fails its test, whatever the test itself saw: a report of the
 * race detector (the server is built with it, AGENTS.md §10) and a panic, also one that net/http
 * caught in a handler. The Go runtime writes these at the start of a line; the server's own log
 * lines are JSON.
 */
export function judgeLog(log: readonly string[]): string[] {
  const findings: string[] = [];
  if (log.some((line) => line.includes('WARNING: DATA RACE')))
    findings.push('the race detector reported a data race in the server');
  if (log.some((line) => /^(panic: |fatal error: )|\bhttp: panic serving /.test(line)))
    findings.push('the server panicked');
  return findings;
}

async function start(
  features: string,
  options: ServerOptions,
  smtpAddr?: string,
): Promise<{ child: ChildProcess; ready: Ready; log: string[] }> {
  const child = spawn(BINARY, [], {
    env: {
      ...process.env,
      SCHULKERN_ENV: 'development',
      SCHULKERN_FEATURES: features,
      // The race detector waits a second at every exit for reports still being written; the server has stopped everything by then.
      GORACE: 'atexit_sleep_ms=50',
      SCHULKERN_E2E_ENV: options.env,
      SCHULKERN_E2E_HOST: options.host,
      SCHULKERN_DEMO: options.demo ? '1' : '',
      SCHULKERN_COMMUNE_MAIL: options.communeMail ? '1' : '',
      SCHULKERN_DEMO_VIDEOS_URL: options.videosUrl,
      SCHULKERN_DEMO_MAIL_DOMAIN: options.mailDomain,
      SCHULKERN_E2E_FRESH: options.fresh ? '1' : '',
      SCHULKERN_E2E_LOST_FIELD_KEY: options.lostFieldKey === true ? '1' : options.lostFieldKey || '',
      SCHULKERN_E2E_WITHOUT_LAST_EPOCH: options.withoutLastEpoch ? '1' : '',
      ...sessionEnv(features, options),
      ...(smtpAddr ? { SCHULKERN_TEST_SMTP_ADDR: smtpAddr } : {}),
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
export async function launchServer(
  features: string,
  testInfo: Pick<TestInfo, 'attach' | 'status' | 'expectedStatus'>,
  options: ServerOptions = NO_OPTIONS,
): Promise<{ server: Server; process: ChildProcess; close(): Promise<void> }> {
  const smtp: SmtpStub | undefined =
    options.refuseMail.length > 0 ? await startSmtpStub(options.refuseMail) : undefined;
  let started: Awaited<ReturnType<typeof start>>;
  try {
    started = await start(features, options, smtp?.addr);
  } catch (error) {
    await smtp?.close();
    throw error;
  }
  const { child, ready, log } = started;

  const control = async (method: string, path: string, body?: unknown): Promise<Response> => {
    const response = await fetch(ready.control + path, {
      method,
      headers: { Authorization: `Bearer ${ready.token}` },
      body: body === undefined ? undefined : JSON.stringify(body),
    }).catch((error: unknown) => {
      // fetch says only "fetch failed"; why (connection refused, reset, closed) is in its cause.
      const cause = error instanceof Error && error.cause instanceof Error ? `: ${error.cause.message}` : '';
      throw new Error(`control ${method} ${path}: ${error instanceof Error ? error.message : String(error)}${cause}`);
    });
    if (!response.ok) throw new Error(`control ${method} ${path}: ${response.status} ${await response.text()}`);
    return response;
  };
  const clockAnswer = async (response: Response) => new Date(((await response.json()) as { now: string }).now);
  const stats = async () => (await (await control('GET', '/stats')).json()) as Stats;

  let baseline: Stats;
  try {
    // Taken before the test touches the server; the leak check compares against it. The control
    // listener leaves its own goroutines out of the count and keeps no connection open
    // (cmd/schulkern-e2e/goroutines.go), so calls at once and calls in a row measure the same.
    baseline = await stats();
  } catch (error) {
    if (running(child)) child.kill('SIGKILL');
    await smtp?.close();
    throw error;
  }
  recordIdleRss(ready.database, baseline.rss_bytes);

  const server: Server = {
    url: ready.url,
    database: ready.database,
    start: new Date(ready.start),
    clock: {
      now: async () => clockAnswer(await control('GET', '/clock')),
      set: async (instant) => clockAnswer(await control('POST', '/clock', { set: new Date(instant).toISOString() })),
      advance: async (duration) => clockAnswer(await control('POST', '/clock', { advance: duration })),
    },
    quiesce: async () => void (await control('POST', '/quiesce')),
    releaseYear: async () => void (await control('POST', '/school-year/release')),
    changeLogEntry: async (entry) => void (await control('POST', '/access-log/change', { entry })),
    stats,
    hang: () => {
      child.kill('SIGSTOP');
      return () => void child.kill('SIGCONT');
    },
    feedbackToken: ready.feedback_token,
    sendMail: async (message) =>
      void (await control('POST', '/mail', { from: 'schule@demo.schulkern.test', ...message })),
    loseFiles: () => {
      for (const name of readdirSync(ready.blobs)) rmSync(join(ready.blobs, name), { recursive: true });
    },
    oauth: {
      identity: async (provider, who) => void (await control('POST', '/oauth/identity', { provider, ...who })),
    },
  };

  // Asks the server to stop and returns what went wrong, if anything. Whatever it is (a server
  // that ended during the test, a hanging shutdown, a dead control listener): no process outlives
  // its test. A killed server cannot drop its clone; the next run's sweep does (global-setup.ts).
  const stop = async (): Promise<string | undefined> => {
    const ended = () => describeExit(child.exitCode, child.signalCode);
    if (!running(child)) return `schulkern-e2e exited with ${ended()} during the test`;
    const exit = once(child, 'exit', { signal: AbortSignal.timeout(EXIT_PATIENCE_MS) }).then(
      () => true,
      () => false,
    );
    try {
      const refused = await control('POST', '/shutdown').then(
        () => undefined,
        (error: unknown) => (error instanceof Error ? error.message : String(error)),
      );
      if (refused !== undefined) {
        // Gone between the look above and the request, or alive without a control listener.
        if (!running(child)) return `schulkern-e2e exited with ${ended()} during the test`;
        return `schulkern-e2e did not take the request to shut down (${refused}); it was killed`;
      }
      if (!(await exit))
        return `schulkern-e2e did not exit within ${EXIT_PATIENCE_MS / 1000} s of the request to shut down; it was killed`;
      if (child.exitCode !== 0)
        return `schulkern-e2e exited with ${ended()} after the request to shut down; it must exit cleanly (it drops its database clone on the way out)`;
      return undefined;
    } finally {
      if (running(child)) child.kill('SIGKILL');
    }
  };

  const close = async () => {
    const failures: string[] = [];
    try {
      // Leak check (AGENTS.md §6.6). The browser context is closed by now (it depends on baseURL,
      // which depends on the server fixture), so the server must come back to rest: no connection,
      // stream or subscriber, and no goroutine more than before the test.
      const leak = !running(child)
        ? undefined
        : await expect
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
              (error: unknown) => (error instanceof Error ? error.message : 'the leak check failed'),
            );
      // A server that ended meanwhile fails the leak check on its request; its exit says more.
      if (leak !== undefined && running(child)) {
        failures.push(leak);
        // What still runs explains the leak: the goroutine profile with labels and stacks.
        const goroutines = await control('GET', '/debug/pprof/goroutine?debug=1').then(
          (response) => response.text(),
          () => undefined,
        );
        if (goroutines !== undefined) {
          await testInfo.attach('goroutines', { body: goroutines, contentType: 'text/plain' });
        }
      }
      const stopped = await stop();
      if (stopped !== undefined) failures.push(stopped);
    } finally {
      // The server is gone: its mail server of the test goes too.
      await smtp?.close();
      // Whatever happened above, also an error of the harness itself: the server's output is
      // judged and attached, because it is what explains a failure.
      failures.unshift(...judgeLog(log));
      keepLog(log, ready.database);
      if (failures.length > 0 || testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach('server-log', { body: log.join('\n'), contentType: 'text/plain' });
      }
    }
    if (failures.length > 0) throw new Error(`${failures.join('\n\n')}\n\n(see the attached server-log)`);
  };

  return { server, process: child, close };
}

export const test = base.extend<
  HarnessOptions & { server: Server; launch: (options?: Partial<ServerOptions>) => Promise<Server> }
>({
  features: ['', { option: true }],
  gallery: [false, { option: true }],
  env: ['', { option: true }],
  demo: [false, { option: true }],
  videosUrl: ['', { option: true }],
  mailDomain: ['', { option: true }],
  sessions: [true, { option: true }],
  saveSessions: [false, { option: true }],
  fresh: [false, { option: true }],
  withoutLastEpoch: [false, { option: true }],
  refuseMail: [[], { option: true }],
  communeMail: [false, { option: true }],
  host: ['', { option: true }],
  lostFieldKey: [false, { option: true }],

  server: async (
    {
      features,
      env,
      demo,
      videosUrl,
      mailDomain,
      sessions,
      saveSessions,
      fresh,
      withoutLastEpoch,
      refuseMail,
      communeMail,
      host,
      lostFieldKey,
    },
    use,
    testInfo,
  ) => {
    const { server, close } = await launchServer(features, testInfo, {
      env,
      demo,
      videosUrl,
      mailDomain,
      sessions,
      saveSessions,
      fresh,
      withoutLastEpoch,
      refuseMail,
      communeMail,
      host,
      lostFieldKey,
    });
    try {
      await use(server);
    } finally {
      await close();
    }
  },

  // A further server of the same kind for tests that need two (isolation, restarts). Each has its
  // own clone and clock and goes through the same leak check and shutdown as the test's server.
  launch: async (
    {
      features,
      env,
      demo,
      videosUrl,
      mailDomain,
      sessions,
      fresh,
      withoutLastEpoch,
      refuseMail,
      communeMail,
      host,
      lostFieldKey,
    },
    use,
    testInfo,
  ) => {
    const extra: { close(): Promise<void> }[] = [];
    try {
      await use(async (options?: Partial<ServerOptions>) => {
        const started = await launchServer(features, testInfo, {
          env,
          demo,
          videosUrl,
          mailDomain,
          sessions,
          saveSessions: false,
          fresh,
          withoutLastEpoch,
          refuseMail,
          communeMail,
          host,
          lostFieldKey,
          ...options,
        });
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
