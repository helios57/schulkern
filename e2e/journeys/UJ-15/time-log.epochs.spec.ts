import type { Page } from '@playwright/test';
import type { Server } from '../../fixtures/harness';
import type { Mail } from '../../fixtures/mail';
import { CompletionStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { recordSelf } from '../../fixtures/completions';
import { signIn } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { decideSelf, proposeSelf } from '../../fixtures/self';

// UJ-15.S33, E18 (slice 2F.4, feature epochs, boards SelfModule and SelfModuleReview; REQ-CUST-ACAD-025): Nora logs the time of her
// approved self module Solar-Wetterstation (1.5 WS); the coach sees the log live in the review; the field errors save nothing and keep
// the rest of the input; after the coach records the completion the log is read-only.

/** Nora signs in again after the clock jumped by weeks. */
async function noraAgain(server: Server, mail: Mail, newPage: () => Promise<Page>): Promise<Page> {
  const page = await newPage();
  await signIn(page, server, mail, seed.people.nora.email);
  return page;
}

async function approvedSelf(server: Parameters<typeof proposeSelf>[1], w: Awaited<ReturnType<typeof coachWorld>>) {
  const id = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
  await decideSelf(w.lukas, server, id, true);
  return id;
}

test.describe('UJ-15 the time log of a self module', () => {
  test('Nora logs three entries, changes one, adds and deletes one; Lukas sees the log live, nobody is told, after the completion it is read-only @UJ-15.S33 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const id = await approvedSelf(server, w);
    await server.clock.set('2026-11-13T09:00:00+01:00');
    await server.quiesce();
    const nora = await noraAgain(server, mail, newPage);
    const noticesBefore = await noticeTexts(w.lukas);

    await w.lukas.goto(`/coachees/self-modules/${id}`);
    await expect(w.lukas.getByTestId('tl.empty')).toHaveText('Noch keine Einträge.');
    await nora.goto(`/plan/self-module/${id}`);
    await expect(nora.getByTestId('tl.summary')).toHaveText('Diese Woche 0 min · insgesamt 0 min · geplant 1,5 WS');

    const log = async (day: string, minutes: string, note: string) => {
      await nora.getByTestId('tl.day').fill(day);
      await nora.getByTestId('tl.minutes').fill(minutes);
      await nora.getByTestId('tl.note').fill(note);
      await nora.getByTestId('tl.save').click();
    };
    await log('2026-11-10', '45', 'Sensor gelötet');
    await expect(nora.getByTestId('tl.entry')).toHaveCount(1);
    await log('2026-11-11', '60', 'Gehäuse gebaut');
    await expect(nora.getByTestId('tl.entry')).toHaveCount(2);
    await log('2026-11-13', '30', 'Messwerte notiert');
    await expect(nora.getByTestId('tl.entry')).toHaveCount(3);
    // The form is empty again after a save, ready for the next entry.
    await expect(nora.getByTestId('tl.minutes')).toHaveValue('');

    // The second one is changed to 50 minutes.
    await nora.getByTestId('tl.entry').filter({ hasText: 'Gehäuse gebaut' }).getByTestId('tl.entry.edit').click();
    await expect(nora.getByTestId('tl.minutes')).toHaveValue('60');
    await nora.getByTestId('tl.minutes').fill('50');
    await nora.getByTestId('tl.save').click();
    await expect(nora.getByTestId('tl.entry').filter({ hasText: 'Gehäuse gebaut' })).toContainText('50 min');
    await expect(nora.getByTestId('tl.minutes')).toHaveValue('');
    // A further entry is logged and taken away again.
    await log('2026-11-12', '20', 'Test');
    await expect(nora.getByTestId('tl.entry')).toHaveCount(4);
    await nora.getByTestId('tl.entry').filter({ hasText: 'Test' }).getByTestId('tl.entry.delete').click();
    await expect(nora.getByTestId('tl.entry')).toHaveCount(3);

    // Newest first, with the totals.
    await expect(nora.getByTestId('tl.entry.day')).toHaveText(['13.11.2026', '11.11.2026', '10.11.2026']);
    await expect(nora.getByTestId('tl.entry.minutes')).toHaveText(['30 min', '50 min', '45 min']);
    await expect(nora.getByTestId('tl.summary')).toHaveText(
      'Diese Woche 2 h 5 min · insgesamt 2 h 5 min · geplant 1,5 WS',
    );
    await shot('UJ-15.S33', 'SelfModule', nora);

    // Lukas sees the same log live in the review, read-only; no minimum is checked and nobody gets a notice.
    await expect(w.lukas.getByTestId('tl.summary')).toHaveText(
      'Diese Woche 2 h 5 min · insgesamt 2 h 5 min · geplant 1,5 WS',
    );
    await expect(w.lukas.getByTestId('tl.entry.note')).toHaveText([
      'Messwerte notiert',
      'Gehäuse gebaut',
      'Sensor gelötet',
    ]);
    await expect(w.lukas.getByTestId('tl.form')).toHaveCount(0);
    await shot('UJ-15.S33', 'SelfModuleReview', w.lukas);
    expect(await noticeTexts(w.lukas)).toEqual(noticesBefore);

    // The coach records the completion: the log is read-only for Nora, without a reload.
    await recordSelf(w.lukas, server, id, CompletionStatus.COMPLETION_STATUS_COMPLETED, 'Sauber gearbeitet.');
    await expect(nora.getByTestId('tl.locked')).toHaveText(
      'Der Abschluss ist erfasst: das Protokoll ist nur noch zum Lesen.',
    );
    await expect(nora.getByTestId('tl.form')).toHaveCount(0);
    await expect(nora.getByTestId('tl.entry.edit')).toHaveCount(0);
    await expect(nora.getByTestId('tl.entry.delete')).toHaveCount(0);
  });

  test('a minute count outside 5 to 600, a date in the future, before the epoch and a long note are refused field by field and nothing is saved @UJ-15.E18', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const id = await approvedSelf(server, w);
    await server.clock.set('2026-11-13T09:00:00+01:00');
    await server.quiesce();
    const nora = await noraAgain(server, mail, newPage);
    await nora.goto(`/plan/self-module/${id}`);
    await expect(nora.getByTestId('tl.empty')).toBeVisible();

    const attempt = async (day: string, minutes: string, note: string) => {
      await nora.getByTestId('tl.day').fill(day);
      await nora.getByTestId('tl.minutes').fill(minutes);
      await nora.getByTestId('tl.note').fill(note);
      await nora.getByTestId('tl.save').click();
    };
    const form = nora.getByTestId('tl.form');
    await attempt('2026-11-13', '0', 'Notiz');
    await expect(form).toContainText('Zwischen 5 und 600 Minuten.');
    // The rest of the input stays.
    await expect(nora.getByTestId('tl.note')).toHaveValue('Notiz');
    await expect(nora.getByTestId('tl.day')).toHaveValue('2026-11-13');
    await shot('UJ-15.E18', 'SelfModule', nora);
    await attempt('2026-11-13', '700', 'Notiz');
    await expect(form).toContainText('Zwischen 5 und 600 Minuten.');
    await attempt('2026-11-20', '30', 'Notiz');
    await expect(form).toContainText('Das Datum liegt in der Zukunft.');
    await attempt('2026-10-20', '30', 'Notiz');
    await expect(form).toContainText('Das Datum liegt ausserhalb der Epoche.');
    await attempt('2026-11-13', '30', 'n'.repeat(201));
    await expect(form).toContainText('Höchstens 200 Zeichen.');
    await expect(nora.getByTestId('tl.minutes')).toHaveValue('30');
    // Nothing was saved, also not after a reload.
    await expect(nora.getByTestId('tl.entry')).toHaveCount(0);
    await nora.reload();
    await expect(nora.getByTestId('tl.empty')).toBeVisible();
    // And 600 minutes on the last day of the epoch pass the same checks.
    await server.clock.set('2026-12-18T09:00:00+01:00');
    await server.quiesce();
    const later = await noraAgain(server, mail, newPage);
    await later.goto(`/plan/self-module/${id}`);
    await later.getByTestId('tl.day').fill('2026-12-18');
    await later.getByTestId('tl.minutes').fill('600');
    await later.getByTestId('tl.save').click();
    await expect(later.getByTestId('tl.entry')).toHaveCount(1);
    await expect(later.getByTestId('tl.entry.minutes')).toHaveText('10 h');
  });
});
