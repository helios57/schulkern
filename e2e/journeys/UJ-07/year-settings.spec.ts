import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition as master } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/health';
import { staffId } from '../../fixtures/lists';
import { choose, inYear } from '../../fixtures/next-year';
import { child, inPreparation } from '../../fixtures/school-year';

// UJ-07.S34: the settings of the preparation hold at once for the proposal and for nothing set by hand (slice 11A.2c; REQ-CUST-GOV-063; board Rollover).

const SIMON = 'Simon Hunziker';
const field = (page: Page, id: string) => page.getByTestId(`schoolyear.settings.${id}`);

test.describe('UJ-07 the settings of the preparation', () => {
  test('last grade, coach at a change of the level, check and waiting time @UJ-07.S34 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await inPreparation(page, server, mail, '2027-05-20');
    await withRpc(page, server, async (rpc) => {
      const simon = await staffId(rpc, SIMON);
      // Emma changes the level with a coach of her own; Laura has one by hand.
      await firstValueFrom(
        rpc.transport.request(master, master.methods.moveCoachees, {
          idempotencyKey: crypto.randomUUID(),
          studentIds: [(await inYear(rpc, 'Emma Vogel')).studentId],
          coachUserId: simon,
          message: '',
          undoable: false,
        }),
      );
      await choose(rpc, 'Laura Dubach', { coachUserId: simon });
    });
    await server.quiesce();
    const told = (await mail.recipients()).length;
    const open = async () => {
      await page.goto('/school-year');
      await page.getByTestId('schoolyear.tab.settings').click();
    };
    const save = async () => {
      await field(page, 'save').click();
      await expect(field(page, 'saved')).toContainText('Gespeichert.');
    };
    const meta = async (name: string, coach: string) => {
      await page.goto('/school-year/children');
      await expect(child(page, name).getByTestId('schoolyear.child.meta')).toHaveText(`OS 7 · OS 7/8 · ${coach}`);
    };

    await meta('Emma Vogel', SIMON);
    await open();
    await expect(field(page, 'finish')).toHaveText('Damit schliessen 9 Kinder die Schule ab.');
    await field(page, 'coach').selectOption({ label: 'neu bestimmen' });
    await save();
    await meta('Emma Vogel', 'Petra Lang');
    await meta('Laura Dubach', SIMON);

    // What a last grade means stands there before it is saved.
    await open();
    await field(page, 'lastGrade').selectOption({ label: '8 · 6. Klasse' });
    await expect(field(page, 'finish')).toHaveText('Damit schliessen 31 Kinder die Schule ab.');
    await shot('UJ-07.S34', 'Rollover');
    await save();
    await page.goto('/school-year');
    await expect(page.getByTestId('schoolyear.number.go')).toContainText('31 schliessen ab');
    await open();
    await field(page, 'lastGrade').selectOption({ label: '11 · OS 9' });
    await field(page, 'weeks').uncheck();
    await field(page, 'wait').selectOption({ label: '10 Minuten' });
    await save();
    await page.reload();
    await expect(field(page, 'weeks')).not.toBeChecked();
    await expect(field(page, 'wait').locator('option:checked')).toHaveText('10 Minuten');
    await meta('Laura Dubach', SIMON);

    // One entry for each setting, and nobody is told.
    await page.goto('/audit');
    const change = page.getByTestId('audit.change');
    await expect(change.filter({ hasText: 'Letzte Klassenstufe der Schule' })).toHaveCount(2);
    for (const text of [
      'Beim Wechsel der Stufe wird der Coach neu bestimmt',
      'Halbtage und Mittagessen werden nicht jedes Jahr geprüft',
      'Freigabe des Schuljahres zurücknehmen: 30 → 10 Minuten',
    ])
      await expect(change.filter({ hasText: text })).toHaveCount(1);
    await server.quiesce();
    expect(await mail.recipients()).toHaveLength(told);
  });
});
