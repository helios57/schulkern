import { execFileSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { existsSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { BINARY, DEMO_MAIL_DOMAINS, REPO, sessionDirOf } from './harness';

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
 *    Then it builds the demo templates (`schulkern-e2e demo-templates`, DEMO_MAIL_DOMAINS): the demo
 *    reset writes a whole school year through the services and takes seconds, so it runs once per
 *    build and domain here, and a demo test's server only clones its result. A part of a sharded run without a
 *    demo spec says that it needs none (SCHULKERN_E2E_DEMO_TEMPLATES=0, ci/gates-inner.sh).
 * 3. Names the run's two session templates (the second for the servers with the lunch) and generates the field key of all its servers (AGENTS.md
 *    §6.8 Sessions): the setup project (setup/sessions.setup.ts) signs the staff personas in for
 *    real once and keeps that database under the name; every test's server clones its one. The workers
 *    inherit both through the environment. The returned teardown drops the templates and the
 *    stored browser states.
 */
export default function globalSetup(): () => void {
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
  if (process.env['SCHULKERN_E2E_DEMO_TEMPLATES'] !== '0')
    execFileSync(BINARY, ['demo-templates', ...DEMO_MAIL_DOMAINS], { cwd: backend, stdio: 'inherit' });

  // Starts with the run's ID when the gates name one, so their leftover check sees it (testfx.Leftover).
  const run = /^[0-9a-f]{8}$/.test(process.env['SCHULKERN_TEST_RUN_ID'] ?? '')
    ? process.env['SCHULKERN_TEST_RUN_ID']!
    : '';
  const named = () => `schulkern_ss_${run}${randomBytes(12).toString('hex').slice(run.length)}`;
  const templates = [named(), named()] as const;
  [process.env['SCHULKERN_E2E_SESSION_TEMPLATE'], process.env['SCHULKERN_E2E_LUNCH_TEMPLATE']] = templates;
  process.env['SCHULKERN_E2E_FIELD_KEYS'] = `v1:${randomBytes(32).toString('hex')}`;

  return () => {
    for (const template of templates) {
      rmSync(sessionDirOf(template), { recursive: true, force: true });
      execFileSync('go', ['run', './tools/dbsweep', '-drop', template], { cwd: backend, stdio: 'inherit' });
    }
  };
}
