import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { GovernanceServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/governance';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { setUpGrids } from '../../fixtures/grids';
import type { Server } from '../../fixtures/harness';
import { inviteLinkIn } from '../../fixtures/invite';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-17.S76, E54: a child moves to the next level during the year (slice 2D.15, feature epochs, boards PersonDetail,
// PersonEdit, CoachPlans and Planner; REQ-CUST-GOV-028, REQ-CUST-ACAD-038, ADR-24). The levels are those of UJ-17.S71,
// the grids those of UJ-17.S69; the school admin writes them, the Epoch 3 offerings and Timo Brun (3 · 1. Klasse, class
// Basisstufe at Spielhausen, coach Lukas Meier, mother Claire Brun) through the domain services. The day is 2026-12-08,
// when the Epoch 3 window is open.

const people = MasterDataServiceDefinition;
const catalog = CatalogServiceDefinition;
const settings = SettingsServiceDefinition;
const spielhausen = seed.grids.grids[0]!;
const DAY = '2026-12-08T09:00:00+01:00';
const CLAIRE = { first: 'Claire', last: 'Brun', email: 'claire.brun@example.ch' };
const YEAR = seed.roster.schoolYear;
const lukasMail = seed.people.lukas.email;
const petra = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

interface World {
  timo: string;
  claire: Page;
}

/** The neutral notice emails a person got so far. */
async function noticeMails(server: Server, mail: Mail, address: string): Promise<number> {
  await server.quiesce();
  return (await mail.to(address)).filter((m) => m.text.includes('Mitteilung für dich')).length;
}

/** The levels, grids and offerings, Timo and his mother, who accepts her invitation on her own page. */
async function setUp(fx: { page: Page; server: Server; mail: Mail; newPage: () => Promise<Page> }): Promise<World> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const timo = await withRpc(page, server, async (admin) => {
    const grids = await setUpGrids(admin);
    const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
    await createModule(admin, 'Schulgarten', '', ModuleKind.MODULE_KIND_GUIDED, 10);
    await offer(admin, await moduleId(admin, 'Schulgarten'), 'Simon Hunziker', {
      epochId,
      weekday: 4,
      firstWindow: 4,
      lastWindow: 4,
    });
    await createModule(admin, 'Werken', 'Werken', ModuleKind.MODULE_KIND_GUIDED, 10);
    await offer(admin, await moduleId(admin, 'Werken'), 'Lukas Meier', {
      epochId,
      weekday: 4,
      firstWindow: 1,
      lastWindow: 1,
      gridId: grids[spielhausen.name]!,
    });
    const classes = await firstValueFrom(admin.transport.request(people, people.methods.listClasses, {}));
    const mine = await firstValueFrom(admin.transport.request(catalog, catalog.methods.listMyOfferings, {}));
    const created = await firstValueFrom(
      admin.transport.request(people, people.methods.createStudent, {
        idempotencyKey: crypto.randomUUID(),
        firstName: 'Timo',
        lastName: 'Brun',
        birthDate: undefined,
        locale: 'de-CH',
        email: '',
        grade: 3,
        classId: classes.classes.find((c) => c.name === 'Basisstufe')!.id,
        coachUserId: mine.teachers.find((t) => t.name === 'Lukas Meier')!.userId,
        guardians: [{ firstName: CLAIRE.first, lastName: CLAIRE.last, email: CLAIRE.email }],
      }),
    );
    const person = await firstValueFrom(admin.transport.request(people, people.methods.getPerson, { id: created.id }));
    await firstValueFrom(
      admin.transport.request(people, people.methods.invitePeople, {
        idempotencyKey: crypto.randomUUID(),
        ids: [person.person!.guardians[0]!.guardianId],
      }),
    );
    return created.id;
  });
  await server.quiesce();
  const claire = await newPage();
  const [invitation] = await mail.to(CLAIRE.email);
  await claire.goto(inviteLinkIn(invitation!));
  await claire.getByTestId('auth.invite.accept').click();
  await claire.getByTestId('auth.invite.finish').click();
  await expect(claire).toHaveURL('/');
  return { timo, claire };
}

/** Claire's planner for Timo: the grid it draws and the titles of the offerings it lists on Thursday. */
async function planner(claire: Page): Promise<{ grid: string }> {
  await claire.goto('/plan');
  await expect(claire.getByTestId('plan.grid')).toBeVisible();
  return { grid: (await claire.getByTestId('planner.grid').textContent()) ?? '' };
}

async function notices(page: Page): Promise<string[]> {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.entry').first()).toBeVisible();
  return page.getByTestId('notifications.entry.what').allTextContents();
}

/** The audit rows of a student's level. */
async function levelAudit(page: Page, server: Server): Promise<string[]> {
  return withRpc(page, server, async (rpc) => {
    const trail = await firstValueFrom(
      rpc.transport.request(GovernanceServiceDefinition, GovernanceServiceDefinition.methods.listAuditEntries, {
        from: undefined,
        to: undefined,
        actorUserId: '',
        actions: ['STUDENT_LEVEL_SET'],
        overridesOnly: false,
        pageToken: '',
        limit: 0,
      }),
    );
    return trail.entries.map((e) => `${e.before} → ${e.after}`).reverse();
  });
}

/** The level a raw call asks for, as the name of a level of the school. */
async function levelIdOf(rpc: RawRpc, name: string): Promise<string> {
  const school = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
  return school.settings!.levels.find((l) => l.name === name)!.id;
}

test.describe('UJ-17 a child moves to the next level during the year', () => {
  test('the school admin sets Timo to the Mittelstufe; his planner draws Mittelstufe Spielhausen; the family and the coach are told @UJ-17.S76 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { timo, claire } = await setUp({ page, server, mail, newPage });
    const claireBefore = await noticeMails(server, mail, CLAIRE.email);
    const lukasBefore = await noticeMails(server, mail, lukasMail);

    // Before: Standardraster, the level of his grade.
    expect((await planner(claire)).grid).toBe('Zeitraster: Standardraster');
    await page.goto(`/people/${timo}`);
    await expect(page.getByTestId('people.person.grade')).toHaveText('1. Klasse');
    await expect(page.getByTestId('level.line')).toContainText('Stufe Unterstufe · nach Klassenstufe');
    await shot('UJ-17.S76', 'PersonDetail');

    // Stufe ändern: the choice lists the level of his grade first, then the others in the order of their grades.
    await page.getByTestId('level.change').click();
    await expect(page).toHaveURL(`/people/${timo}/edit?stufe=1`);
    const choice = page.getByTestId('level.option');
    await expect(choice).toHaveCount(5);
    await expect(page.getByTestId('level.form').locator('label')).toHaveText([
      'Unterstufe (nach Klassenstufe)',
      'Spielgruppe',
      'Kindergarten',
      'Mittelstufe',
      'Oberstufe',
    ]);
    await shot('UJ-17.S76', 'PersonEdit');
    await page.getByTestId('level.form').getByLabel('Mittelstufe').check();
    await page.getByTestId('level.save').click();

    // Back on his page: the level by hand until the end of the school year, the grade unchanged.
    await expect(page).toHaveURL(`/people/${timo}`);
    await expect(page.getByTestId('level.line')).toContainText(
      `Stufe Mittelstufe · von Hand, bis Ende Schuljahr ${YEAR}`,
    );
    await expect(page.getByTestId('level.reset')).toHaveText('Auf Klassenstufe zurücksetzen');
    await expect(page.getByTestId('people.person.grade')).toHaveText('1. Klasse');
    await shot('UJ-17.S76', 'PersonDetail');

    // Claire's planner follows live: Mittelstufe Spielhausen with its times, its offering Werken on Thursday.
    await expect(claire.getByTestId('planner.grid')).toHaveText(`Zeitraster: ${spielhausen.name}`);
    await expect(claire.getByTestId('plan.grid')).not.toContainText('Coaching');
    const thursday = claire.getByTestId('plan.day').nth(3);
    await clickIfNarrow(thursday);
    for (const [i, w] of spielhausen.windows.entries()) {
      await expect(claire.locator(`[data-e2e="plan.cell"][data-day="4"][data-window="${i + 1}"]`)).toContainText(
        `${w.start}–${w.end}`,
      );
    }
    await expect(claire.getByTestId('plan.option.title').filter({ hasText: 'Werken' })).toHaveCount(1);
    await expect(claire.getByTestId('plan.option.title').filter({ hasText: 'Schulgarten' })).toHaveCount(0);
    await shot('UJ-17.S76', 'Planner', claire);

    // Claire and his coach read the notice, by Karin Tobler; the school admin who did it is not told; one audit row.
    const text = `Timo hat jetzt die Stufe Mittelstufe (bis Ende Schuljahr ${YEAR}).`;
    expect(await notices(claire)).toContain(text);
    await expect(claire.getByTestId('notifications.entry.by').first()).toContainText('Karin Tobler');
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(await notices(lukas)).toContain(text);
    await page.goto('/notifications');
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByTestId('notifications.entry.what').filter({ hasText: text })).toHaveCount(0);
    expect(await noticeMails(server, mail, CLAIRE.email)).toBe(claireBefore + 1);
    expect(await noticeMails(server, mail, lukasMail)).toBe(lukasBefore + 1);
    expect(await levelAudit(page, server)).toEqual(['Unterstufe → Mittelstufe']);
  });

  test('the secretary reads only; three raw calls are refused; the coach resets the level in Coachees @UJ-17.E54 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const { timo, claire } = await setUp({ page, server, mail, newPage });
    const mittel = await withRpc(page, server, async (admin) => {
      const level = await levelIdOf(admin, 'Mittelstufe');
      await firstValueFrom(
        admin.transport.request(people, people.methods.setStudentLevel, {
          idempotencyKey: crypto.randomUUID(),
          studentId: timo,
          levelId: level,
        }),
      );
      return level;
    });
    expect(mittel).not.toBe('');
    expect((await planner(claire)).grid).toBe(`Zeitraster: ${spielhausen.name}`);

    // The secretary sees the level and its origin, without the actions.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto(`/people/${timo}`);
    await expect(andrea.getByTestId('level.line')).toContainText(
      `Stufe Mittelstufe · von Hand, bis Ende Schuljahr ${YEAR}`,
    );
    await expect(andrea.getByTestId('level.change')).toHaveCount(0);
    await expect(andrea.getByTestId('level.reset')).toHaveCount(0);
    await shot('UJ-17.E54', 'PersonDetail', andrea);

    // The raw RPC: the secretary, Petra Lang (not his coach) and Claire Brun are refused; nothing changes.
    const petraPage = await newPage();
    await signIn(petraPage, server, mail, petra.email);
    const refused = async (who: Page): Promise<GrpcStatus | undefined> => {
      const rpc = await rawRpc(who.request, server.url);
      try {
        await firstValueFrom(
          rpc.transport.request(people, people.methods.setStudentLevel, {
            idempotencyKey: crypto.randomUUID(),
            studentId: timo,
            levelId: await levelIdOf(rpc, 'Unterstufe'),
          }),
        );
        return undefined;
      } catch (error) {
        return (error as { code?: GrpcStatus }).code;
      } finally {
        rpc.close();
      }
    };
    for (const who of [andrea, petraPage, claire]) {
      expect(await refused(who)).toBe(GrpcStatus.PERMISSION_DENIED);
    }
    await andrea.reload();
    await expect(andrea.getByTestId('level.line')).toContainText(`Mittelstufe · von Hand, bis Ende Schuljahr ${YEAR}`);
    expect(await levelAudit(page, server)).toEqual(['Unterstufe → Mittelstufe']);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const lukasBefore = await notices(lukas);

    // The coach resets it in Coachees.
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.row').filter({ hasText: 'Timo Brun' }).click();
    await expect(lukas.getByTestId('coach.detail')).toBeVisible();
    await expect(lukas.getByTestId('coach.detail.level')).toContainText(
      `Stufe Mittelstufe · von Hand, bis Ende Schuljahr ${YEAR}`,
    );
    await shot('UJ-17.E54', 'CoachPlans', lukas);
    await lukas.getByTestId('level.reset').click();
    await expect(lukas.getByTestId('coach.detail.level')).toContainText('Stufe Unterstufe · nach Klassenstufe');
    await expect(lukas.getByTestId('level.reset')).toHaveCount(0);
    await shot('UJ-17.E54', 'CoachPlans', lukas);

    // His planner draws the Standardraster again; Claire is told, the coach who reset it is not.
    await expect(claire.getByTestId('planner.grid')).toHaveText('Zeitraster: Standardraster');
    expect(await notices(claire)).toContain('Timo hat wieder die Stufe Unterstufe.');
    expect(await notices(lukas)).toEqual(lukasBefore);
    expect(await levelAudit(page, server)).toEqual(['Unterstufe → Mittelstufe', 'Mittelstufe → Unterstufe']);
  });
});
