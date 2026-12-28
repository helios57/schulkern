import type { Page } from '@playwright/test';
import { PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { PickupServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/pickup';
import { Role } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { LEO, MAEL, RETO, call, key, personId } from '../../fixtures/comm';
import { SECRET, restrict, textOf } from '../../fixtures/family';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { currentCode } from '../../fixtures/totp';
import { guardianAccepts } from '../../fixtures/week';

// UJ-10.S50 and E51 (slice 9B.2, board PickupRestrictions; REQ-CUST-SAFE-012): the one form for a pickup restriction, and two school admins at once.

const row = (page: Page, person: string) => page.getByTestId('restrictions.row').filter({ hasText: person });

test.describe('UJ-10 pickup restrictions', () => {
  test('recorded for somebody without an account, changed and ended @UJ-10.S50 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const father = await newPage();
    await guardianAccepts(page, father, server, mail, RETO);
    await restrict(page, server, MAEL.name, RETO.name);
    await expect(father.getByTestId('family.askSchool')).toBeVisible();
    const claudia = await newPage();
    await signIn(claudia, server, mail, seed.people.claudia.email);
    const banners = claudia.getByTestId('pickup.banner.title');
    await expect(banners).toHaveText(['Abholverbot: Reto Wyss darf Mael nicht abholen.']);

    await page.goto('/people');
    await page.getByTestId('people.tab.restrictions').click();
    await expect(row(page, RETO.name).getByTestId('restrictions.row.state')).toHaveText('Aktiv');
    await page.getByTestId('restrictions.record').click();
    // Nothing is saved without a child, a person and the number of the decision.
    await page.getByTestId('restrictions.form.save').click();
    await expect(page.getByTestId('restrictions.form')).toContainText('Bitte ein Kind wählen.');
    await expect(page.getByTestId('restrictions.form')).toContainText('Bitte die Nummer des Entscheids angeben.');
    await page.getByTestId('restrictions.form.child').selectOption({ label: LEO.name });
    await page.getByTestId('restrictions.form.person').selectOption({ label: 'Andere Person' });
    await page.getByTestId('restrictions.form.name').fill('Peter Muster');
    await page.getByTestId('restrictions.form.reference').fill('KESB 2027-020');
    await expect(page.getByTestId('restrictions.form.effect')).toContainText('sehen das Verbot sofort in Rot');
    await shot('UJ-10.S50', 'PickupRestrictions');
    await page.getByTestId('restrictions.form.save').click();
    await expect(page.getByTestId('restrictions.note')).toHaveText(
      'Gespeichert. Betreuung und Sekretariat sehen es sofort.',
    );
    await expect(banners).toHaveText([
      'Abholverbot: Peter Muster darf Leo nicht abholen.',
      'Abholverbot: Reto Wyss darf Mael nicht abholen.',
    ]);

    // A last day for the restriction of Reto.
    await row(page, RETO.name).getByTestId('restrictions.edit').click();
    await expect(page.getByTestId('restrictions.form.about')).toHaveText('Mael Wyss: nicht durch Reto Wyss');
    await page.getByTestId('restrictions.form.until').fill('31072027');
    await expect(page.getByTestId('restrictions.form.until')).toHaveValue('31.07.2027');
    await page.getByTestId('restrictions.form.save').click();
    await expect(row(page, RETO.name).getByTestId('restrictions.row.meta')).toContainText('11.01.2027 bis 31.07.2027');
    await expect(claudia.getByTestId('pickup.banner.meta').last()).toHaveText(
      'Gültig 11.01.2027 bis 31.07.2027 · Dokument KESB 2027-014',
    );
    await expect(claudia.getByTestId('pickup.banner.act').last()).toContainText('auch nicht ausnahmsweise');
    await shot('UJ-10.S50', 'Guardians', claudia);

    // The authority lifted it: the page asks before it ends.
    await row(page, RETO.name).getByTestId('restrictions.end').click();
    await expect(page.getByTestId('restrictions.ending')).toContainText('Eine Ausnahme für einen Tag gibt es nicht.');
    await shot('UJ-10.S50', 'PickupRestrictions');
    await page.getByTestId('restrictions.end.confirm').click();
    await expect(page.getByTestId('restrictions.note')).toHaveText('Beendet. Das Verbot gilt nicht mehr.');
    await expect(row(page, RETO.name).getByTestId('restrictions.row.state')).toHaveText('Beendet');
    await expect(row(page, RETO.name).getByTestId('restrictions.edit')).toHaveCount(0);
    await expect(banners).toHaveText(['Abholverbot: Peter Muster darf Leo nicht abholen.']);
    await expect(father.getByTestId('family.askSchool')).toHaveCount(0);
    await expect(father.getByTestId('shell.bell.count')).toHaveCount(0);

    // One audit row each, with who it names.
    await page.goto('/audit');
    const trail = page.getByTestId('audit.row').filter({ hasText: 'Abholverbot' });
    await expect(trail).toHaveCount(4);
    await expect(trail.first()).toContainText(
      'Abholverbot für Reto Wyss beendet: KESB 2027-014, ab 11.01.2027 bis 31.07.2027',
    );
  });

  test('two school admins have the same restriction open @UJ-10.E51', async ({ page, server, mail, newPage, shot }) => {
    await useSession(page, 'karin');
    await restrict(page, server, MAEL.name, RETO.name);
    const ruth = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
    await call(page, server, MasterDataServiceDefinition, 'setRoles', {
      idempotencyKey: key(),
      id: await personId(page, server, PersonKind.PERSON_KIND_STAFF, ruth.name),
      roles: [Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN],
      seen: 'TEACHER',
    });
    const other = await newPage();
    await signIn(other, server, mail, ruth.email);
    await other.goto('/people/restrictions');
    const edit = async (who: Page, reference: string) => {
      await row(who, RETO.name).getByTestId('restrictions.edit').click();
      await who.getByTestId('restrictions.form.reference').fill(reference);
    };
    await page.goto('/people/restrictions');
    await edit(page, 'KESB 2027-030');
    await edit(other, 'KESB 2027-031');
    await other.getByTestId('restrictions.form.save').click();
    await expect(row(other, RETO.name).getByTestId('restrictions.row.meta')).toContainText('KESB 2027-031');

    // Karin saves second: nothing is overwritten and what she typed is still there.
    await page.getByTestId('restrictions.form.save').click();
    await expect(page.getByTestId('restrictions.stale')).toContainText('Es wurde nichts gespeichert');
    await expect(page.getByTestId('restrictions.form.reference')).toHaveValue('KESB 2027-030');
    await expect(page.getByTestId('restrictions.form.save')).toBeDisabled();
    await shot('UJ-10.E51', 'PickupRestrictions');
    await page.getByTestId('restrictions.stale.reload').click();
    await expect(page.getByTestId('restrictions.form.reference')).toHaveValue('KESB 2027-031');

    // The other one ends it: the page says so instead of saving.
    await row(other, RETO.name).getByTestId('restrictions.end').click();
    await other.getByTestId('restrictions.end.confirm').click();
    await expect(other.getByTestId('restrictions.note')).toBeVisible();
    await page.getByTestId('restrictions.form.reference').fill('KESB 2027-032');
    await page.getByTestId('restrictions.form.save').click();
    await page.getByTestId('restrictions.stale.reload').click();
    await expect(page.getByTestId('restrictions.note')).toHaveText('Jemand hat dieses Verbot inzwischen beendet.');
    await expect(row(page, RETO.name).getByTestId('restrictions.row.meta')).toContainText('KESB 2027-031');
  });

  test('an account with the name of the person @UJ-10.E53', async ({ page, server, newPage, shot }) => {
    await useSession(page, 'karin');
    // Lukas has the page of Mael open when a restriction names his account: it closes at once and says no reason.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const mael = await personId(page, server, PersonKind.PERSON_KIND_STUDENT, MAEL.name);
    await lukas.goto(`/student/${mael}`);
    await expect(lukas.getByTestId('people.read.name')).toHaveText(MAEL.name);
    // His tablet lost the network before.
    const tablet = await newPage();
    await useSession(tablet, 'lukas');
    await tablet.goto(`/student/${mael}`);
    await expect(tablet.getByTestId('people.read.name')).toHaveText(MAEL.name);
    await tablet.context().setOffline(true);
    const user = await personId(page, server, PersonKind.PERSON_KIND_STAFF, seed.people.lukas.name);
    await call(page, server, PickupServiceDefinition, 'savePickupRestriction', {
      idempotencyKey: key(),
      studentId: mael,
      personName: seed.people.lukas.name,
      userId: user,
      reference: 'KESB 2027-019',
    });
    await expect(lukas.getByTestId('people.read.missing')).toBeVisible();
    await expect(lukas.getByTestId('shell.main')).not.toContainText(MAEL.name);
    expect(await textOf(lukas)).not.toMatch(SECRET);
    await tablet.context().setOffline(false);
    await expect(tablet.getByTestId('people.read.missing')).toBeVisible();
    await expect(tablet.getByTestId('shell.main')).not.toContainText(MAEL.name);
    const record = async (child: string, name: string) => {
      await page.goto('/people/restrictions');
      await page.getByTestId('restrictions.record').click();
      await page.getByTestId('restrictions.form.child').selectOption({ label: child });
      await page.getByTestId('restrictions.form.person').selectOption({ label: 'Andere Person' });
      await page.getByTestId('restrictions.form.name').fill(name);
      await page.getByTestId('restrictions.form.reference').fill('KESB 2027-020');
      await page.getByTestId('restrictions.form.save').click();
    };
    await record(LEO.name, 'Lukas Meier');
    await expect(page.getByTestId('restrictions.form.matches')).toContainText('Lukas Meier (Lehrperson)');
    await page.getByTestId('restrictions.form.save').click();
    await expect(page.getByTestId('restrictions.form.match.error')).toBeVisible();
    await shot('UJ-10.E53', 'PickupRestrictions');
    await page.getByTestId('restrictions.form.match.nobody').check();
    await page.getByTestId('restrictions.form.save').click();
    await expect(page.getByTestId('restrictions.note')).toContainText('Gespeichert.');
    await expect(row(page, 'Lukas Meier').getByTestId('restrictions.row.matches')).toHaveCount(0);

    await record(LEO.name, 'Peter Muster');
    await expect(page.getByTestId('restrictions.note')).toContainText('Gespeichert.');
    await page.goto('/people/new');
    await page.getByTestId('people.new.staff').click();
    await page.getByTestId('people.new.firstName').fill('Peter');
    await page.getByTestId('people.new.lastName').fill('Muster');
    await page.getByTestId('people.new.email').fill('peter.muster@example.ch');
    await page.getByTestId(`people.new.role.${Role.ROLE_TEACHER}`).check();
    await page.getByTestId('people.new.save').click();
    await expect(page.getByTestId('people.new.restricted')).toContainText('der ein Kind nicht abholen darf');
    await shot('UJ-10.E53', 'PersonEdit');
    await page.getByTestId('people.new.restricted.anyway').click();
    await expect(page.getByTestId('people.person.name')).toHaveText('Peter Muster');

    await page.goto('/');
    await expect(page.getByTestId('people.dashboard.restricted')).toContainText('ein Konto trägt den Namen der Person');
    await shot('UJ-10.E53', 'Dashboard');
    await page.getByTestId('people.dashboard.restricted').click();
    await expect(row(page, 'Peter Muster').getByTestId('restrictions.row.matches')).toContainText('Peter Muster');
    await page.getByTestId('restrictions.row.matches.decide').click();
    await page.getByTestId('restrictions.form.match').check();
    await page.getByTestId('restrictions.form.save').click();
    await expect(page.getByTestId('restrictions.note')).toContainText('Gespeichert.');
    await expect(page.getByTestId('restrictions.row.matches')).toHaveCount(0);
  });

  test('recorded by mistake, with the second factor @UJ-10.E54', async ({ page, server, shot }) => {
    await useSession(page, 'karin');
    await restrict(page, server, MAEL.name, RETO.name);
    await page.goto('/people/restrictions');
    await server.clock.advance('11m');
    await row(page, RETO.name).getByTestId('restrictions.end').click();
    await page.getByTestId('restrictions.end.mistaken').check();
    await page.getByTestId('restrictions.end.confirm').click();
    await expect(page.getByTestId('restrictions.end.error')).toHaveText('Bitte sag kurz, was falsch war.');
    await page.getByTestId('restrictions.end.reason').fill('Falsches Kind gewählt');
    await page.getByTestId('restrictions.end.confirm').click();
    await expect(page.getByTestId('shell.stepUp.title')).toBeVisible();
    await page.getByTestId('shell.stepUp.cancel').click();
    await expect(page.getByTestId('restrictions.end.reason')).toHaveValue('Falsches Kind gewählt');
    await page.getByTestId('restrictions.end.confirm').click();
    const { secret } = storedFactor(server, 'karin', seed.people.karin.email);
    await page.getByTestId('shell.stepUp.code').fill(await currentCode(server, secret));
    await page.getByTestId('shell.stepUp.submit').click();
    await expect(page.getByTestId('restrictions.note')).toHaveText('Beendet und als irrtümlich erfasst vermerkt.');
    await expect(row(page, RETO.name).getByTestId('restrictions.row.state')).toHaveText('Irrtümlich erfasst');
    await expect(row(page, RETO.name).getByTestId('restrictions.row.reason')).toHaveText(
      'Grund: Falsches Kind gewählt',
    );
    await shot('UJ-10.E54', 'PickupRestrictions');
  });
});
