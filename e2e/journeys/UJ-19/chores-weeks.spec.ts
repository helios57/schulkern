import { GrpcStatus } from 'nggorpc';
import { expect, test } from '../../fixtures';
import { chores, openChores } from '../../fixtures/chores';
import { pdfText } from '../../fixtures/exports';
import { download } from '../../fixtures/lists';
import { signIn, storedFactor } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-19.E23: a week of holidays is no chore week (issue 205, REQ-CUST-OPS-019; board ChoreList). The day is Monday 2026-11-02; the autumn holidays are
// the weeks 42 and 43.

const { lukas } = seed.people;

test.describe('UJ-19 the chore weeks', () => {
  test('Leo has Pflanzen giessen for the weeks 41 to 44, which are two chore weeks @UJ-19.E23 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2026-11-02T08:00:00+01:00');
    storedFactor(server, 'lukas', lukas.email);
    await signIn(page, server, mail, lukas.email);
    await openChores(page);
    await page.getByTestId('chores.view.items').click();
    await page.getByTestId('chores.add').click();
    await page.getByTestId('chores.name').fill('Pflanzen giessen');
    await page.getByTestId('chores.save').click();
    await page.getByTestId('chores.view.people').click();

    await page.getByTestId('chores.weeks.give').click();
    await page.getByTestId('chores.weeks.child').selectOption({ label: 'Leo Keller' });
    await page.getByTestId('chores.weeks.chore').selectOption({ label: 'Pflanzen giessen' });
    await page.getByTestId('chores.weeks.first').selectOption({ label: 'Woche 41, 05.10.2026' });
    await page.getByTestId('chores.weeks.last').selectOption({ label: 'Woche 44, 26.10.2026' });
    const offered = await page.getByTestId('chores.weeks.last').locator('option').allInnerTexts();
    expect(offered.slice(0, 2).map((t) => t.trim())).toEqual(['Woche 41, 05.10.2026', 'Woche 44, 26.10.2026']);
    await shot('UJ-19.E23', 'ChoreList');
    await page.getByTestId('chores.weeks.save').click();
    const leo = page.getByTestId('chores.student').filter({ hasText: 'Leo Keller' });
    await expect(leo).toContainText('Wochen 41 bis 44');

    await page.getByTestId('chores.week').selectOption({ label: 'Woche 41, 05.10.2026' });
    await leo.getByTestId('chores.check.done').click();
    await expect(leo.getByTestId('chores.check.done')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('chores.week.after').click();
    await expect(page.getByTestId('chores.week').locator('option:checked')).toHaveText('Woche 44, 26.10.2026');
    await expect(leo.getByTestId('chores.check.done')).toHaveAttribute('aria-pressed', 'false');
    await leo.getByTestId('chores.check.open').click();
    await expect(leo.getByTestId('chores.notDone')).toHaveText('1 Mal nicht gemacht');
    await shot('UJ-19.E23', 'ChoreList');

    // The same week by hand is refused, and nothing is saved.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const own = (await chores(rpc, 'listChoreClasses', {})).classes.find((c) => c.name === '3./4. Klasse')!;
      const read = async () =>
        (await chores(rpc, 'getClassChores', { classId: own.classId })).students.find((s) => s.lastName === 'Keller')!
          .assignments[0]!;
      const given = await read();
      const week42 = { year: 2026, month: 10, day: 12 };
      const call = chores(rpc, 'setChoreCheck', {
        idempotencyKey: crypto.randomUUID(),
        assignmentId: given.id,
        weekStart: week42,
        done: true,
      });
      expect(await codeOf(call)).toBe(GrpcStatus.FAILED_PRECONDITION);
      expect((await read()).checks).toHaveLength(2);
    } finally {
      rpc.close();
    }

    await page.getByTestId('chores.view.print').click();
    await page.getByTestId('chores.print.first').selectOption({ label: 'Woche 41, 05.10.2026' });
    await page.getByTestId('chores.print.last').selectOption({ label: 'Woche 44, 26.10.2026' });
    const text = pdfText((await download(page, 'chores.pdf')).data);
    for (const week of [41, 44]) expect(text).toContain(`${week}`);
    for (const week of ['12.10.', '19.10.', 'Woche 42', 'Woche 43']) expect(text).not.toContain(week);
  });
});
