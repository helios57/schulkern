import { expect, test } from '../../fixtures';
import { NORA, coachWorld } from '../../fixtures/coach';
import { holzWorld } from '../../fixtures/exports';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { PETRA, noticeCount } from '../../fixtures/weekplans';

// UJ-16.S11, S12: recording the completions of an offering from the to-do on the start page, and *Nicht abgeschlossen* with percents
// and a comment (slices 2F.1 and 2F.2, feature epochs, boards TeacherWeek and TeacherModule; REQ-CUST-ACAD-018).

const MIRIAM = seed.roster.staff.find((s) => s.name === 'Miriam Hofer')!;

test.describe('UJ-16 completions of an offering', () => {
  test('the to-do Abschlüsse eintragen leads to the tab: 9 of 11 saved, two stay open and the to-do counts down @UJ-16.S11 @phone', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 11);
    await server.clock.set('2026-12-15T09:00:00+01:00');
    await server.quiesce();
    const miriam = await newPage();
    await signIn(miriam, server, mail, MIRIAM.email);
    const before = await noticeCount(miriam, server);

    // The start page names the offering with its 11 open participants.
    await w.lukas.goto('/');
    const todo = w.lukas.getByTestId('week.todo.completions');
    await expect(todo.getByTestId('week.todo.title')).toHaveText('Abschlüsse eintragen');
    await expect(todo.getByTestId('week.todo.sub')).toHaveText('Holzwerkstatt II: 11 offen');
    await shot('UJ-16.S11', 'TeacherWeek', w.lukas);
    await todo.click();
    const rows = w.lukas.getByTestId('cmp.row');
    await expect(rows).toHaveCount(11);

    // Eight Abgeschlossen, one Nicht abgeschlossen with a comment; the last two stay open.
    const names: string[] = [];
    for (let i = 0; i < 8; i++) {
      names.push((await rows.nth(i).getByTestId('cmp.name').textContent())!.trim());
      await rows.nth(i).getByTestId('cmp.yes').click();
    }
    names.push((await rows.nth(8).getByTestId('cmp.name').textContent())!.trim());
    await rows.nth(8).getByTestId('cmp.no').click();
    await rows.nth(8).getByTestId('cmp.sheet').click();
    await rows.nth(8).getByTestId('cmp.comment').fill('Drei Aufträge fehlen.');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Änderungen noch nicht gespeichert.');
    await shot('UJ-16.S11', 'TeacherModule', w.lukas);
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');
    await expect(w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' })).toHaveCount(2);
    await expect(rows.nth(8).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await server.quiesce();
    const hers = names.filter((n) => seed.roster.students.find((s) => s.name === n)?.coach === 'Miriam Hofer').length;
    expect(hers).toBeGreaterThan(0);
    expect(await noticeCount(miriam, server)).toBe(before + hers);

    // The to-do counts down to the two that are open, and is gone when all are recorded.
    await w.lukas.goto('/');
    await expect(w.lukas.getByTestId('week.todo.completions').getByTestId('week.todo.sub')).toHaveText(
      'Holzwerkstatt II: 2 offen',
    );
    await w.lukas.getByTestId('week.todo.completions').click();
    const open = rows.filter({ has: w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' }) });
    await expect(open).toHaveCount(2);
    for (const i of [1, 0]) await open.nth(i).getByTestId('cmp.yes').click();
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('11 von 11 eingetragen');
    await w.lukas.goto('/');
    await expect(w.lukas.getByTestId('week.todos')).toBeVisible();
    await expect(w.lukas.getByTestId('week.todo.completions')).toHaveCount(0);
  });

  test('Nicht abgeschlossen with 45 % tests, 60 % assignments and a comment: Nora, her mother and her coach are told @UJ-16.S12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { mirjam: true });
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    const before = {
      nora: await noticeCount(w.nora, server),
      mirjam: await noticeCount(w.mirjam!, server),
      lukas: await noticeCount(w.lukas, server),
      petra: await noticeCount(petra, server),
    };

    await petra.goto(`/modules/offering/${w.world.offerings['recht']}?tab=completion`);
    const row = petra.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await row.getByTestId('cmp.no').click();
    await row.getByTestId('cmp.sheet').click();
    await row.getByTestId('cmp.tests').fill('45');
    await row.getByTestId('cmp.tasks').fill('60');
    await row.getByTestId('cmp.comment').fill('Drei Aufträge fehlen.');
    await shot('UJ-16.S12', 'TeacherModule', petra);
    await petra.getByTestId('cmp.save').click();
    await expect(row.getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await expect(petra.getByTestId('cmp.status')).toHaveText('Gespeichert.');
    await petra.reload();
    const saved = petra.getByTestId('cmp.row').filter({ hasText: NORA.name });
    await saved.getByTestId('cmp.sheet').click();
    await expect(saved.getByTestId('cmp.tests')).toHaveValue('45');
    await expect(saved.getByTestId('cmp.tasks')).toHaveValue('60');
    await expect(saved.getByTestId('cmp.comment')).toHaveValue('Drei Aufträge fehlen.');

    // Nora, her mother and her coach are told once; Petra, who recorded it, is not.
    await server.quiesce();
    expect(await noticeCount(w.nora, server)).toBe(before.nora + 1);
    expect(await noticeCount(w.mirjam!, server)).toBe(before.mirjam + 1);
    expect(await noticeCount(w.lukas, server)).toBe(before.lukas + 1);
    expect(await noticeCount(petra, server)).toBe(before.petra);
    await w.mirjam!.goto('/notifications');
    await expect(w.mirjam!.getByTestId('notifications.entry.what').first()).toHaveText(
      'Abschluss eingetragen: Norah in «Deutsch: Rechtschreibung»: Nicht abgeschlossen.',
    );
  });
});
