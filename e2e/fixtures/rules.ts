import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/governance';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect } from '@playwright/test';
import { withRpc } from './catalog';
import type { Server } from './harness';
import type { RawRpc } from './rpc';

/**
 * The preconditions and calls of the grades that also see a grid (slice 2D.17; UJ-17.S79, E57, E58, UJ-16.E27;
 * REQ-CUST-ACAD-043): *6 · 4. Klasse* is the grade of Mael Wyss, Rafael Oberli, Samuel Rüegg and Tobias Suter.
 */
export const RULE_GRADE = 6;
export const RULE_LABEL = '6 · 4. Klasse';
export const RULE_CLASS = '3./4. Klasse';
export const RULE_STUDENTS = ['Mael Wyss', 'Rafael Oberli', 'Samuel Rüegg', 'Tobias Suter'];

/** The IDs of the sites by name. */
export async function siteIds(rpc: RawRpc): Promise<Record<string, string>> {
  const svc = SettingsServiceDefinition;
  const settings = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
  return Object.fromEntries(settings.sites.map((s) => [s.name, s.id]));
}

/** Saves the rules of a grid through the raw RPC: `<code>:<message>` of a refusal, undefined when it was saved. */
export async function ruleRefusal(
  rpc: RawRpc,
  gridId: string,
  rules: { grade: number; siteId: string }[],
): Promise<string | undefined> {
  const catalog = CatalogServiceDefinition;
  try {
    await firstValueFrom(
      rpc.transport.request(catalog, catalog.methods.saveGridGradeRules, {
        idempotencyKey: crypto.randomUUID(),
        opened: undefined,
        gridId,
        rules: rules.map((r) => ({ ...r, siteName: '', studentCount: 0, students: [] })),
      }),
    );
    return undefined;
  } catch (error) {
    const failure = error as { code?: number; message?: string };
    return `${failure.code}:${failure.message}`;
  }
}

/** Moves a class to a site, through the settings as the school admin does. */
export async function moveClass(rpc: RawRpc, className: string, siteName: string): Promise<void> {
  const svc = SettingsServiceDefinition;
  const people = MasterDataServiceDefinition;
  const settings = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getSchoolSettings, {}))).settings!;
  const site = settings.sites.find((s) => s.name === siteName)!;
  const cls = (await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}))).classes.find(
    (c) => c.name === className,
  )!;
  await firstValueFrom(
    rpc.transport.request(svc, svc.methods.saveSchoolSettings, {
      idempotencyKey: crypto.randomUUID(),
      expectedVersion: settings.version,
      section: {
        $case: 'sites',
        sites: {
          sites: settings.sites,
          classes: [{ id: cls.id, siteId: site.id, fromSiteId: '' }],
          rooms: [],
          travel: [],
        },
      },
    }),
  );
}

/** *Zeitfenster* with the grid chosen. */
export async function openGrid(page: Page, grid: string): Promise<void> {
  await page.goto('/settings/time-windows');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Zeitfenster');
  await page.getByTestId('tw.grid.select').selectOption({ label: grid });
  await expect(page.getByTestId('tw.grid.scope')).toBeVisible();
}

/** The audit rows of the rules of grids as "before → after", oldest first. */
export async function ruleAudit(page: Page, server: Server): Promise<string[]> {
  return withRpc(page, server, async (rpc) => {
    const trail = await firstValueFrom(
      rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
        from: undefined,
        to: undefined,
        actorUserId: '',
        actions: ['SETTINGS_CHANGED'],
        overridesOnly: false,
        pageToken: '',
        limit: 0,
      }),
    );
    return trail.entries
      .filter((e) => e.field === 'grid_grade_rules')
      .map((e) => `${e.before} → ${e.after}`)
      .reverse();
  });
}

/** The stored rules of a grid as "grade/site" (the site "" for every site), by grade. */
export async function ruleList(rpc: RawRpc, gridId: string): Promise<string[]> {
  const catalog = CatalogServiceDefinition;
  const list = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listGridGradeRules, { gridId }));
  return list.rules.map((r) => `${r.grade}/${r.siteId}`);
}
