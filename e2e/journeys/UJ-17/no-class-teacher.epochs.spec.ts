import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import type { Server } from '../../fixtures/harness';
import { offerAll } from '../../fixtures/behalf';
import { setUpSites } from '../../fixtures/grids';
import { signIn, useSession } from '../../fixtures/login';
import { openEntry } from '../../fixtures/nav';
import { openPerson } from '../../fixtures/roster';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { studentIds } from '../../fixtures/week';

// UJ-17.S88, E72, E107: a school without class teachers never sees the term (slice 2E.10, boards Classes, PersonDetail, PersonEdit
// and SettingsSchool; REQ-CUST-GOV-029). The set-up gives every student an own coach and clears the class teacher of every
// class; the optional field of the class form stays, and the first class teacher brings the column and the sentences back.

const people = MasterDataServiceDefinition;
const roster = seed.roster;
const LEO = roster.students.find((s) => s.name === 'Leo Keller')!;
const NORA = roster.students.find((s) => s.persona === seed.people.nora.persona)!;

/** Every student keeps her coach by an own assignment, then no class has a class teacher: the school works with coaches only. */
async function withoutClassTeachers(page: Page, server: Server): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const ids = await studentIds(rpc);
    const listed = await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}));
    const teacher = (name: string) => listed.teachers.find((t) => t.name === name)!.id;
    for (const c of listed.classes) {
      const save = (classTeacherId: string) =>
        firstValueFrom(
          rpc.transport.request(people, people.methods.saveClass, {
            idempotencyKey: crypto.randomUUID(),
            opened: undefined,
            classId: c.id,
            name: c.name,
            siteId: '',
            classTeacherId,
            confirmNoCoach: false,
          }),
        );
      // A student whose coach is the class teacher has no assignment of her own: with another teacher in the class the
      // move below writes it, and clearing the class teacher then leaves nobody without a coach.
      await save(teacher('Ruth Ammann'));
      const defaulted = roster.students.filter((s) => s.class === c.name && s.coach === c.classTeacherName);
      if (defaulted.length > 0) {
        await firstValueFrom(
          rpc.transport.request(people, people.methods.moveCoachees, {
            idempotencyKey: crypto.randomUUID(),
            studentIds: defaulted.map((s) => ids.get(s.name)!),
            coachUserId: teacher(c.classTeacherName),
            message: '',
            undoable: false,
          }),
        );
      }
      await save('');
    }
  } finally {
    rpc.close();
  }
}

const classRows = (page: Page) => page.getByTestId('people.classes.class');

test.describe('UJ-17 a school without class teachers', () => {
  test('no screen names a class teacher where no class has one: Klassen und Coaches, the person page, Person hinzufügen, the class form @UJ-17.S88 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-10-06T10:00:00+02:00');
    await server.quiesce();
    await useSession(page, 'karin');
    await withoutClassTeachers(page, server);

    // Klassen und Coaches: no column, and the lead sentence speaks of the coach only.
    await page.goto('/people/classes');
    await expect(classRows(page)).toHaveCount(roster.classes.length);
    await expect(page.getByTestId('people.classes.class.teacher')).toHaveCount(0);
    await expect(page.getByTestId('people.classes.table')).not.toContainText('Klassenlehrperson');
    await expect(page.getByTestId('people.classes.lead')).toHaveText(
      'Jede Schülerin und jeder Schüler hat einen Coach (Lernbegleitung). Der Coach begleitet und bestätigt den Epochenplan.',
    );
    await expect(page.locator('main')).not.toContainText('Klassenlehrperson');
    await shot('UJ-17.S88', 'Classes');

    // Leo Keller: the class and his coach, nothing about a class teacher.
    await openPerson(page, LEO.name);
    await expect(page.getByTestId('people.person.class')).toHaveText('3./4. Klasse');
    await expect(page.getByTestId('people.person.coach')).toHaveText('Lukas Meier');
    await shot('UJ-17.S88', 'PersonDetail');

    // Person hinzufügen: no entry for the class teacher, and the help says what no choice means.
    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.list.add').click();
    await expect(page).toHaveURL('/people/new');
    await page.getByTestId('people.new.class').selectOption({ label: '3./4. Klasse' });
    const coach = page.getByTestId('people.new.coach');
    await expect(coach.locator('option').first()).toHaveText('Kein Coach');
    await expect(coach).not.toContainText('Klassenlehrperson');
    await expect(page.getByText('Ohne Auswahl hat sie keinen Coach.')).toBeVisible();
    await shot('UJ-17.S88', 'PersonEdit');

    // On the phone the settings stand behind Mehr.
    const more = page.getByTestId('shell.more');
    if (await more.isVisible()) {
      await more.click();
      await expect(page.getByTestId('shell.nav.settings')).toBeVisible();
      await shot('UJ-17.S88', 'PersonEdit');
    }

    // The class form of the settings keeps the optional field.
    await openEntry(page, 'settings');
    await expect(page).toHaveURL('/settings');
    await page
      .getByTestId('settings.classes.item')
      .filter({ has: page.getByTestId('settings.classes.item.name').getByText('3./4. Klasse', { exact: true }) })
      .getByTestId('settings.classes.item.edit')
      .click();
    await expect(page.getByTestId('settings.class.form').getByTestId('settings.class.teacher')).toBeVisible();

    // A coach in this school opens the enrol panel of an offering and enrols a coachee: no class teacher is needed.
    const ruth = await newPage();
    await signIn(ruth, server, mail, seed.roster.staff.find((x) => x.name === 'Ruth Ammann')!.email);
    const rpc = await rawRpc(page.request, server.url);
    try {
      await offerAll(rpc, [{ title: 'Singen', teacher: 'Miriam Hofer', weekday: 3, window: 1, tenths: 10 }]);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    await ruth.goto('/modules');
    await ruth.getByTestId('modules.view.all').click();
    await chooseEpoch(ruth, 2);
    await ruth
      .getByTestId('modules.row')
      .filter({ has: ruth.getByTestId('modules.row.title').getByText('Singen', { exact: true }) })
      .getByTestId('modules.row.people')
      .click();
    await expect(ruth.getByTestId('severalClass.open')).toHaveCount(0);
    await ruth.getByTestId('severalStudents.open').click();
    await expect(ruth.getByTestId('severalStudents.row')).toHaveCount(7);
    await ruth.getByTestId('severalStudents.search').fill('Pfister');
    await ruth.getByTestId('severalStudents.row.check').check();
    await ruth.getByTestId('severalStudents.submit').click();
    await expect(ruth.getByTestId('severalStudents.note')).toContainText('eingeschrieben');
    await expect(ruth.getByTestId('tm.participant')).toHaveCount(1);
  });

  test('Lukas Meier is set as class teacher of 3./4. Klasse: the column and the class teacher come back, for his class only @UJ-17.E72', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    await withoutClassTeachers(page, server);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');

    await openEntry(page, 'settings');
    await expect(page).toHaveURL('/settings');
    await page
      .getByTestId('settings.classes.item')
      .filter({ has: page.getByTestId('settings.classes.item.name').getByText('3./4. Klasse', { exact: true }) })
      .getByTestId('settings.classes.item.edit')
      .click();
    await page.getByTestId('settings.class.teacher').selectOption({ label: 'Lukas Meier' });
    await page.getByTestId('settings.class.save').click();
    // Every student has her own coach: no *Trotzdem speichern* is asked.
    await expect(page.getByTestId('settings.class.form')).toHaveCount(0);
    await expect(page.getByTestId('settings.class.noCoach')).toHaveCount(0);

    await page.getByTestId('shell.nav.people').click();
    await page.getByTestId('people.tab.classes').click();
    const byName = new Intl.Collator('de-CH');
    await expect(page.getByTestId('people.classes.class.teacher')).toHaveText(
      roster.classes
        .map((c) => c.name)
        .sort(byName.compare)
        .map((name) => (name === '3./4. Klasse' ? 'Lukas Meier' : 'keine')),
    );
    await shot('UJ-17.E72', 'Classes');
    await openPerson(page, LEO.name);
    await expect(page.getByTestId('people.person.class')).toHaveText('3./4. Klasse · Klassenlehrperson Lukas Meier');
    await shot('UJ-17.E72', 'PersonDetail');
    await openPerson(page, NORA.name);
    await expect(page.getByTestId('people.person.class')).toHaveText(NORA.class);

    // Lukas Meier reads the notice of the class teacher set.
    await lukas.goto('/notifications');
    await expect(
      lukas.getByTestId('notifications.entry.what').filter({ hasText: 'Klassenlehrperson von «3./4. Klasse»' }),
    ).toHaveText([/: Lukas Meier$/, /Lukas Meier → Ruth Ammann$/]);
  });

  test('two sites, a class teacher at one: the column stays in the list of the other site @UJ-17.E107', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await withoutClassTeachers(page, server);
    const rpc = await rawRpc(page.request, server.url);
    try {
      const listed = await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}));
      await firstValueFrom(
        rpc.transport.request(people, people.methods.saveClass, {
          idempotencyKey: crypto.randomUUID(),
          classId: listed.classes.find((c) => c.name === '3./4. Klasse')!.id,
          name: '3./4. Klasse',
          siteId: '',
          classTeacherId: listed.teachers.find((t) => t.name === 'Lukas Meier')!.id,
          confirmNoCoach: false,
          opened: undefined,
        }),
      );
      await setUpSites(rpc);
    } finally {
      rpc.close();
    }
    await page.goto('/people/classes');
    const teachers = page.getByTestId('people.classes.class.teacher');
    await page.getByTestId('people.classes.site').selectOption({ label: 'Lernwil' });
    await expect(teachers).toHaveText(['keine', 'keine', 'keine']);
    await shot('UJ-17.E107', 'Classes');
    await page.getByTestId('people.classes.site').selectOption({ label: 'Spielhausen' });
    await expect(teachers).toHaveText(['Lukas Meier', 'keine']);
  });
});
