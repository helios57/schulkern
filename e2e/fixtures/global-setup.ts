import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { BINARY, REPO } from './harness';

/**
 * Builds the test build once per run (the frontend must be built and embedded first). It is built
 * with the race detector (AGENTS.md §10): a race in the server fails the test that provoked it.
 * Only ci/profile.sh switches the detector off (SCHULKERN_E2E_RACE=0), because it distorts profiles.
 */
export default function globalSetup(): void {
  if (!existsSync(join(REPO, 'backend', 'web', 'dist', 'index.html'))) {
    throw new Error('No frontend build is embedded. Run: npm run build -w frontend (ci/gates.sh does it).');
  }
  const race = process.env['SCHULKERN_E2E_RACE'] !== '0';
  execFileSync('go', ['build', ...(race ? ['-race'] : []), '-tags', 'e2e', '-o', BINARY, './cmd/schulkern-e2e'], {
    cwd: join(REPO, 'backend'),
    stdio: 'inherit',
    env: { ...process.env, CGO_ENABLED: race ? '1' : '0' },
  });
}
