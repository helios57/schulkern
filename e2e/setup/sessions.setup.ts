import { mkdirSync } from 'node:fs';
import { test } from '../fixtures';
import { sessionDir } from '../fixtures/harness';
import { STORED_SESSIONS, saveFactor, saveSession, signIn } from '../fixtures/login';
import { seed } from '../fixtures/seed';

// The setup project of every journey run (AGENTS.md §6.8 Sessions): the staff personas sign in for
// real, with the sign-in link and the set-up of their second factor at the fixture instant, one
// after the other. The server keeps its database as the run's session template, which every
// test's server clones, and their browser states are stored for useSession() (fixtures/login.ts).
test.use({ sessions: false, saveSessions: true });

test('the staff personas sign in for real once per run', async ({ newPage, server, mail }) => {
  mkdirSync(sessionDir(), { recursive: true });
  for (const who of STORED_SESSIONS) {
    const page = await newPage();
    await signIn(page, server, mail, seed.people[who].email, true);
    await saveSession(page, who);
    saveFactor(server, seed.people[who].email, who);
  }
  await server.quiesce();
});
