import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { type Page, expect } from '@playwright/test';
import { type Server, sessionDir } from './harness';
import type { Mail, Message } from './mail';
import { seed } from './seed';
import { totpCode, totpStep } from './totp';

const LINK = /https?:\/\/[^\s/]+\/login\/confirm#[\w-]{43}(?=\s|$)/;

/** The mails with a sign-in link, newest first: a notice about something done before may still be on its way to the same person. */
const linksTo = async (mail: Mail, email: string): Promise<Message[]> =>
  (await mail.to(email)).filter((m) => LINK.test(m.text));

/** The sign-in link of a mail: the app's confirm page with the token as the fragment. */
export function linkIn(message: Message): string {
  const link = LINK.exec(message.text);
  expect(link, `the mail holds a sign-in link:\n${message.text}`).not.toBeNull();
  return link![0];
}

/**
 * Signs a guardian or student in for real on the page's browser context, through the two endpoints the
 * login pages call (POST /auth/magic-link, then the mailed link's POST /auth/magic-link/confirm), without
 * drawing the pages. For a journey that needs many sessions and does not test the login screens.
 * For staff the session waits for their second factor then (signIn). Returns the page such a session belongs on.
 */
export async function signInByLink(
  page: Pick<Page, 'request'>,
  server: Server,
  mail: Mail,
  email: string,
): Promise<string> {
  const before = (await linksTo(mail, email)).length;
  const asked = await page.request.post('/auth/magic-link', { data: { email } });
  expect(asked.ok(), `the link for ${email} is sent`).toBe(true);
  await server.quiesce();
  const mails = await linksTo(mail, email);
  expect(mails, 'one new sign-in link').toHaveLength(before + 1);
  const token = new URL(linkIn(mails[0]!)).hash.slice(1);
  const confirmed = await page.request.post('/auth/magic-link/confirm', { data: { token } });
  expect(confirmed.ok(), `the link of ${email} signs in`).toBe(true);
  const { state } = (await confirmed.json()) as { state: string };
  if (state === 'MFA_SETUP_REQUIRED') return '/account/second-factor';
  return state === 'MFA_REQUIRED' ? '/login/totp' : '/';
}

/** A staff member's second factor as this test set it up: the secret and the step of the last code used. */
export interface Factor {
  secret: string;
  lastStep: number;
  recoveryCodes: string[];
}

/** The second factors set up in a test, per server and address. */
const factors = new WeakMap<Server, Map<string, Factor>>();

/** The second factor of a staff member that signIn() set up on this server, if any. */
export function factorOf(server: Server, email: string): Factor | undefined {
  return factors.get(server)?.get(email);
}

/**
 * Asks for a sign-in link on the login page, reads it from Mailpit and confirms it with a click.
 * The page ends where the session goes next: the start page, the set-up of the second factor or
 * the code prompt.
 */
export async function confirmLink(page: Page, server: Server, mail: Mail, email: string): Promise<void> {
  const before = (await linksTo(mail, email)).length;
  await page.goto('/login');
  await page.getByTestId('auth.login.email').fill(email);
  await page.getByTestId('auth.login.send').click();
  await expect(page).toHaveURL('/login/sent');
  await server.quiesce();
  const mails = await linksTo(mail, email);
  expect(mails, 'one new sign-in link').toHaveLength(before + 1);
  await page.goto(linkIn(mails[0]!));
  await page.getByTestId('auth.confirm.submit').click();
  await expect(page).toHaveURL(/\/(account\/second-factor|login\/totp)?$/);
}

/**
 * Signs a person in for real, on the page's browser context: the sign-in link (signInByLink; with `drawn` on the login pages,
 * confirmLink, which the journeys of UJ-01 test; three pages more for every sign-in elsewhere was a good part of a journey's time), and
 * for staff the second factor, as every staff member must (UJ-01.S3): the first time the set-up
 * page with a code computed from the test clock, later the code prompt. When the last code of the
 * person was of the current step, the clock moves on by 30 s first: a code works once (UJ-01.E5).
 * The page ends on the start page of the signed-in shell.
 */
export async function signIn(page: Page, server: Server, mail: Mail, email: string, drawn = false): Promise<void> {
  if (drawn) await confirmLink(page, server, mail, email);
  else await page.goto(await signInByLink(page, server, mail, email));
  const path = new URL(page.url()).pathname;
  if (path === '/account/second-factor') {
    const secret = (await page.getByTestId('auth.setup.secret').textContent())!.trim();
    const now = await server.clock.now();
    await page.getByTestId('auth.setup.code').fill(totpCode(secret, now));
    // Activating hashes the 10 recovery codes with Argon2id (m = 19 MiB, t = 2, in at most 4 slots;
    // under the race detector of the test build and with the other workers busy, that is seconds).
    // That is the time of an answer, not of a live update (LIVE_MS): the answer is awaited, as in
    // UJ-01.S8, and must be a success; then the page is judged.
    const activated = page.waitForResponse((r) => new URL(r.url()).pathname === '/auth/totp/activate');
    await page.getByTestId('auth.setup.submit').click();
    expect((await activated).status(), `the second factor of ${email} is activated`).toBe(200);
    const codes = page.getByTestId('auth.codes.code');
    await expect(codes).toHaveCount(10);
    const recoveryCodes = await codes.allTextContents();
    const perServer = factors.get(server) ?? new Map<string, Factor>();
    factors.set(server, perServer);
    perServer.set(email, { secret, lastStep: totpStep(now), recoveryCodes });
    await page.getByTestId('auth.codes.continue').click();
  } else if (path === '/login/totp') {
    await enterCode(page, server, email);
  }
  await expect(page).toHaveURL(START);
  // The app knows who is signed in: a test that moves the clock now does not make it renew its session first.
  await expect(page.getByTestId('shell.app')).toBeVisible();
}

/** What a page says with every request: whose it is (core/page-owner.ts). For a test that asks an endpoint under /auth itself. */
export async function asPageOf(page: Pick<Page, 'request'>): Promise<Record<string, string>> {
  const { id } = (await (await page.request.get('/auth/session')).json()) as { id: string };
  return { 'X-Schulkern-Account': id };
}

/**
 * Enters the code of the authenticator app on the code prompt (/login/totp), for a staff member
 * whose second factor signIn() set up in this test. When the last code of the person was of the
 * current step, the clock moves on by 30 s first: a code works once (UJ-01.E5).
 */
export async function enterCode(page: Page, server: Server, email: string): Promise<void> {
  const factor = factorOf(server, email);
  expect(factor, `${email} has a second factor this test did not set up`).toBeDefined();
  let now = await server.clock.now();
  if (totpStep(now) <= factor!.lastStep) {
    now = await server.clock.advance('30s');
    await server.quiesce();
  }
  await page.getByTestId('auth.totp.code').fill(totpCode(factor!.secret, now));
  await page.getByTestId('auth.totp.submit').click();
  factor!.lastStep = totpStep(now);
}

/** Where a signed-in person starts: the office on /overview, the kitchen on its list while the lunch is on, everyone else on the start page /. */
export const START = /^[^?#]*:\/\/[^/]+\/(overview|kitchen|pickup)?$/;

/**
 * The staff personas the setup project signs in for real once per run (setup/sessions.setup.ts):
 * their session is in the run's session template, and a test takes it with useSession(). Staff
 * must enter a second factor on every personal session (UJ-01.S3), and setting one up hashes ten
 * recovery codes with Argon2id: that is the auth journeys' to test, not every journey's to repeat
 * (AGENTS.md §6.8 Sessions). Guardians sign in with the link alone and keep doing it in the test.
 */
export const STORED_SESSIONS = ['karin', 'andrea', 'lukas'] as const;
/** With the feature meals also finance and the kitchen; in every other suite they have never signed in. */
export const LUNCH_SESSIONS = [...STORED_SESSIONS, 'thomas', 'elena'] as const;
export type StoredSession = (typeof LUNCH_SESSIONS)[number];

const statePath = (who: StoredSession) => join(sessionDir(), `${who}.json`);

/**
 * Keeps the browser state of a page whose person signIn() signed in. The server measures the
 * session's lifetime on the test clock, which stands at the fixture instant when a test starts;
 * the browser would count the cookie's Max-Age in real time and drop it during a long run, so the
 * stored cookies last as long as the browser context.
 */
export async function saveSession(page: Page, who: StoredSession): Promise<void> {
  const state = await page.context().storageState();
  const cookies = state.cookies.map((cookie) => ({ ...cookie, expires: -1 }));
  writeFileSync(statePath(who), JSON.stringify({ ...state, cookies }));
}

/**
 * Opens the app signed in as a staff persona with the session the setup project stored: the
 * office (karin, andrea) starts on /overview, the kitchen (elena) on its list while the lunch is on, a teacher (lukas) and finance
 * (thomas) on the start page. The test's server
 * must clone the session template (the harness option `sessions`, on by default).
 */
export async function useSession(page: Page, who: StoredSession): Promise<void> {
  const state = JSON.parse(readFileSync(statePath(who), 'utf8')) as {
    cookies: Parameters<ReturnType<Page['context']>['addCookies']>[0];
  };
  await page.context().addCookies(state.cookies);
  await page.goto('/');
  await expect(page).toHaveURL(who === 'karin' || who === 'andrea' ? '/overview' : /:\d+\/(kitchen)?$/);
}

const factorPath = (who: StoredSession) => join(sessionDir(), `${who}.factor.json`);

/**
 * Keeps the second factor the setup project set up for a stored session (its secret, the step of its
 * last code and the recovery codes), so a test that uses the session can enter the code of a
 * step-up (UJ-11.S2). The session template holds the same sealed secret.
 */
export function saveFactor(server: Server, email: string, who: StoredSession): void {
  const factor = factorOf(server, email);
  if (factor) writeFileSync(factorPath(who), JSON.stringify(factor));
}

/** The stored second factor of a stored session, known to this test's server from now on. */
export function storedFactor(server: Server, who: StoredSession, email: string): Factor {
  const factor = JSON.parse(readFileSync(factorPath(who), 'utf8')) as Factor;
  const perServer = factors.get(server) ?? new Map<string, Factor>();
  factors.set(server, perServer);
  perServer.set(email, factor);
  return factor;
}

/**
 * Passes the second factor of a stored session again, at the instant the test's clock stands at: for a
 * sensitive action (step-up, UJ-11.S2) of a test that set the clock back. The stored factor is of the
 * fixture instant, so there it lies in the future and does not count, and a code of the app would be an
 * older one than the last used (UJ-01.E5). A recovery code has no time (UJ-01.S10); it works once, so the second time
 * in a test is `time` 2.
 */
export async function renewFactor(
  page: Page,
  server: Server,
  who: StoredSession,
  email: string,
  time = 1,
): Promise<void> {
  const code = storedFactor(server, who, email).recoveryCodes[time - 1]!;
  const answer = await page.request.post('/auth/recovery/verify', { data: { code }, headers: await asPageOf(page) });
  expect(answer.ok(), `the second factor of ${email} is renewed`).toBe(true);
}

/** Simon Hunziker's address (a teacher of the roster, no stored session): UJ-15.S12, UJ-16.S7. */
export function simonEmail(): string {
  return seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!.email;
}
