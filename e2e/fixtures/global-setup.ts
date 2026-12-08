import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { BINARY, REPO } from './harness';

/**
 * Runs once before the tests of a run.
 *
 * 1. Drops the test databases a killed run left behind (backend/tools/dbsweep): per-test clones
 *    and outdated fixture templates that have no session and are older than a few minutes, so a
 *    run next to this one keeps its databases. A server that is killed cannot drop its clone, so
 *    without this they pile up until PostgreSQL runs out of connections or disk.
 * 2. Builds the test build (the frontend must be built and embedded first). It is built with the
 *    race detector (AGENTS.md §10): a race in the server fails the test that provoked it. Only
 *    ci/profile.sh switches the detector off (SCHULKERN_E2E_RACE=0), because it distorts profiles,
 *    and builds to a path of its own (SCHULKERN_E2E_BINARY, fixtures/harness.ts).
 */
export default function globalSetup(): void {
  if (!existsSync(join(REPO, 'backend', 'web', 'dist', 'index.html'))) {
    throw new Error('No frontend build is embedded. Run: npm run build -w frontend (ci/gates.sh does it).');
  }
  const backend = join(REPO, 'backend');
  execFileSync('go', ['run', './tools/dbsweep'], { cwd: backend, stdio: 'inherit' });

  const race = process.env['SCHULKERN_E2E_RACE'] !== '0';
  execFileSync('go', ['build', ...(race ? ['-race'] : []), '-tags', 'e2e', '-o', BINARY, './cmd/schulkern-e2e'], {
    cwd: backend,
    stdio: 'inherit',
    env: { ...process.env, CGO_ENABLED: race ? '1' : '0' },
  });
}
