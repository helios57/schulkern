import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { TIMO, allowCopy, copyWorld, namePetra, releaseDrafts } from '../../fixtures/copy-enrolments';
import { LEO, NORA, PRIMARY, UPPER } from '../../fixtures/enrol-rules';
import { signIn, useSession } from '../../fixtures/login';
import { noticeList } from '../../fixtures/unlock';
import { moduleId, offer } from '../../fixtures/warnings';
import { PETRA } from '../../fixtures/weekplans';

// UJ-17.S216, S217, S218 (slice 2F.34, #559, feature epochs, boards Epochs and TakenAlong; REQ-CUST-ACAD-104, REQ-CUST-ACAD-105): Petra Lang,
// whom the school admin named, copies an epoch with the enrolments of the levels that allow it, and takes the copy back.

const status = (page: Page) => page.getByTestId('epochs.copy.status');

test.describe('UJ-17 copying an epoch with its enrolments', () => {
  test('the school admin sets for each level whether enrolments are copied, and names Petra Lang to prepare the epochs @UJ-17.S216 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await copyWorld(server, page);
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto('/modules/epochs');
    // For her the address is no page of the epochs yet.
    await expect(petra.getByRole('alert')).toBeVisible();
    await expect(petra.getByTestId('epochs.row')).toHaveCount(0);

    await page.goto('/modules/epochs');
    const copy = (name: string) =>
      page.locator(`[data-e2e="enrolRules.level"][data-level="${name}"]`).getByTestId('enrolRules.copy');
    await expect(copy(PRIMARY)).toHaveValue('never');
    await copy(PRIMARY).selectOption('possible');
    await expect(page.getByTestId('enrolRules.status')).toHaveText('Gespeichert.');
    await expect(page.getByTestId('preparers.none')).toBeVisible();
    await page.getByTestId('preparers.add').selectOption({ label: PETRA.name });
    await expect(page.getByTestId('preparers.name')).toHaveText([PETRA.name]);
    await shot('UJ-17.S216', 'Epochs');
    await page.reload();
    await expect(copy(PRIMARY)).toHaveValue('possible');
    await expect(copy(UPPER)).toHaveValue('never');
    await expect(page.getByTestId('preparers.name')).toHaveText([PETRA.name]);

    // She hears it, and has the epochs without the settings of the school.
    await server.quiesce();
    expect(await noticeList(petra)).toContain(
      'Du bereitest ab jetzt Epochen vor: Daten eintragen und Angebote kopieren.',
    );
    await petra.goto('/modules/epochs');
    await expect(petra.getByTestId('epochs.row').first()).toBeVisible();
    await expect(petra.getByTestId('preparers')).toHaveCount(0);
    await expect(petra.getByTestId('enrolRules.level')).toHaveCount(0);
    await shot('UJ-17.S216', 'Epochs', petra);
  });

  test('Petra makes an epoch, copies Epoch 2 with its enrolments once, takes Leo out and adds another child @UJ-17.S217 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await copyWorld(server, page, async (admin) => {
      await allowCopy(admin);
      await namePetra(admin);
    });
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto('/modules/epochs');
    await petra.getByTestId('epochs.add').click();
    for (const [field, day] of [
      ['start', '26.04.2027'],
      ['end', '30.04.2027'],
      ['enFrom', '05.04.2027'],
      ['enTo', '09.04.2027'],
      ['clFrom', '26.04.2027'],
      ['clTo', '30.04.2027'],
    ] as const)
      await petra.getByTestId(`epochs.${field}`).fill(day);
    await petra.getByTestId('epochs.save').click();
    await expect(petra.getByTestId('epochs.row.name')).toHaveCount(6);
    await petra.getByTestId('epochs.row').nth(5).getByTestId('epochs.row.edit').click();
    await expect(petra.getByTestId('epochs.form.title')).toHaveText('Epoche 6 bearbeiten');

    // Only the levels that allow it: Leo comes along, Nora of the upper level does not.
    await petra.getByTestId('epochs.copy.source').selectOption({ label: 'Epoche 2 · 1 Angebote' });
    await petra.getByTestId('epochs.copy.with').click();
    await petra.getByTestId('epochs.copy.go').click();
    await expect(status(petra)).toContainText('1 Angebote aus Epoche 2 als Entwürfe nach Epoche 6 kopiert.');
    await expect(petra.getByTestId('epochs.copy.already')).toHaveText(
      `Aus Epoche 2 hat ${PETRA.name} heute um 09:00 schon hierher kopiert.`,
    );
    await expect(petra.getByTestId('epochs.copy.go')).toHaveCount(0);
    await shot('UJ-17.S217', 'Epochs', petra);

    await petra.getByTestId('epochs.copy.children').click();
    await expect(petra.getByTestId('taken.epoch')).toHaveText('Epoche 6');
    await expect(petra.getByTestId('taken.offering.title')).toHaveText(['Holzwerkstatt I']);
    await expect(petra.getByTestId('taken.in.name')).toHaveText([LEO.name]);
    const out = petra.getByTestId('taken.out');
    await expect(out.filter({ hasText: NORA.name }).getByTestId('taken.out.reason')).toHaveText(
      'auf ihrer Stufe werden Einschreibungen nicht kopiert',
    );
    await petra.getByTestId('taken.remove').click();
    await expect(petra.getByTestId('taken.in.name')).toHaveCount(0);
    await expect(out.filter({ hasText: LEO.name }).getByTestId('taken.out.reason')).toHaveText('herausgenommen');
    await petra.getByTestId('taken.add').click();
    await petra.getByTestId('taken.add.search').fill(TIMO.name);
    await petra.getByTestId('taken.add.pick').filter({ hasText: TIMO.name }).click();
    await expect(petra.getByTestId('taken.in.name')).toHaveText([TIMO.name]);
    await shot('UJ-17.S217', 'TakenAlong', petra);

    // The coach of the children hears it once, without a name.
    await server.quiesce();
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect((await noticeList(lukas)).filter((n) => n.includes('Epoche 6:'))).toEqual([
      'Einschreibungen deiner Coachees in der Kopie für Epoche 6: 1 übernommen, 1 nicht übernommen.',
    ]);
  });

  test('Petra takes the copy back; what somebody made herself stays, and after a release it is refused @UJ-17.S218 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await copyWorld(server, page, async (admin) => {
      await allowCopy(admin);
      await namePetra(admin);
    });
    await withRpc(page, server, async (admin) =>
      offer(
        admin,
        await moduleId(admin, 'Töpfern'),
        'Ruth Ammann',
        { epochId: world.epoch3, weekday: 3, firstWindow: 1, lastWindow: 1 },
        false,
      ),
    );
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto(`/modules/epochs?epoch=${world.epoch3}`);
    const offerings = petra.getByTestId('epochs.row').nth(2).getByTestId('epochs.row.offerings');
    await petra.getByTestId('epochs.copy.with').click();
    await petra.getByTestId('epochs.copy.go').click();
    await expect(offerings).toHaveText('2');
    await petra.getByTestId('epochs.copy.undo').click();
    await expect(petra.getByTestId('epochs.copy.undo.ask')).toContainText(
      '1 Entwürfe und ihre mitkopierten Einschreibungen werden entfernt.',
    );
    await shot('UJ-17.S218', 'Epochs', petra);
    await petra.getByTestId('epochs.copy.undo.go').click();
    await expect(status(petra)).toHaveText('Die Kopie ist entfernt (1 Entwürfe). Du kannst wieder kopieren.');
    await expect(offerings).toHaveText('1');

    // Copied again, and one offering released: the page says how to go on.
    await petra.getByTestId('epochs.copy.go').click();
    await expect(petra.getByTestId('epochs.copy.already')).toBeVisible();
    await withRpc(page, server, (admin) => releaseDrafts(admin, world.epoch3, 'Holzwerkstatt I'));
    await petra.reload();
    await expect(petra.getByTestId('epochs.copy.released')).toContainText('Einzelne Angebote kannst du');
    await expect(petra.getByTestId('epochs.copy.undo')).toHaveCount(0);
    await shot('UJ-17.S218', 'Epochs', petra);
  });
});
