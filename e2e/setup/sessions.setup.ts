import { mkdirSync } from 'node:fs';
import { test } from '../fixtures';
import { sessionDir } from '../fixtures/harness';
import { LUNCH_SESSIONS, STORED_SESSIONS, saveFactor, saveSession, signIn } from '../fixtures/login';
import { seed } from '../fixtures/seed';

// The setup project of every journey run (AGENTS.md §6.8 Sessions): the staff personas sign in for
// real, with the sign-in link and the set-up of their second factor at the fixture instant, one
// after the other. The server keeps its database as the run's session template (one for the servers with
// the lunch, one for all others), which every test's server clones, and their browser states are stored for useSession() (fixtures/login.ts).
test.use({ sessions: false, saveSessions: true });

for (const { features, who: staff, title } of [
  { features: '', who: STORED_SESSIONS, title: 'the staff personas sign in for real once per run' },
  { features: 'meals', who: LUNCH_SESSIONS, title: 'the staff of the lunch sign in for real once per run' },
]) {
  test.describe(() => {
    test.use({ features });
    test(title, async ({ newPage, server, mail }) => {
      mkdirSync(sessionDir(), { recursive: true });
      for (const who of staff) {
        const page = await newPage();
        await signIn(page, server, mail, seed.people[who].email, true);
        await saveSession(page, who);
        saveFactor(server, seed.people[who].email, who);
      }
      await server.quiesce();
    });
  });
}
