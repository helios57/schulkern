import { expect, test } from '../../fixtures';
import { dayWorld } from '../../fixtures/daysheet';
import { PETRA } from '../../fixtures/lists';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { noticesOf } from '../../fixtures/roll-call';

// UJ-09.S100: the check-in of a module on the day sheet (#521; REQ-CUST-SAFE-016, board DaySheet). It needs the feature epochs alone. The day is Monday
// 2026-11-02; Lukas Meier teaches Mathematik: Prozentrechnen in the fourth window, with Noah Stucki, whose coach is Petra Lang.

const MATHS = 'Mathematik: Prozentrechnen';

test.describe('UJ-09 the check-in of a module', () => {
  test('Lukas ticks his module; that Noah is missing is told to his coach alone, no parent and no office @UJ-09.S100 @phone', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [andrea, petra, family] = [await newPage(), await newPage(), await newPage()];
    await dayWorld(server, andrea);
    await useSession(lukas, 'lukas');
    await signIn(petra, server, mail, PETRA.email);
    await signInByLink(family, server, mail, 'erika.stucki@example.ch');
    await lukas.goto('/modules/daysheet');
    await lukas.getByTestId('ds.date').fill('2026-11-02');
    await lukas.getByTestId('ds.window').nth(3).click();
    await lukas.getByTestId('ds.sort.module').click();
    const maths = lukas.getByTestId('mc.module').filter({ hasText: MATHS });
    await expect(maths).toHaveAttribute('open', '');
    await expect(maths.getByTestId('mc.meta')).toContainText('Lukas Meier');
    await expect(maths.getByTestId('mc.meta')).toContainText('2 Kinder');
    const nora = maths.getByTestId('mc.row').filter({ hasText: 'Norah Keller' });
    await nora.getByTestId('mc.tick').click();
    await expect(nora.getByTestId('mc.by')).toContainText('Lukas Meier, 08:00');
    await maths.getByTestId('mc.finish').click();
    await expect(maths.getByTestId('mc.ask')).toContainText('Es fehlt: Noah Stucki');
    await expect(maths.getByTestId('mc.ask')).toContainText(
      'Es erfahren nur die Lehrpersonen des Moduls und der Coach des Kindes, nicht die Eltern.',
    );
    await shot('UJ-09.S100', 'DaySheet', lukas);
    await maths.getByTestId('mc.ask.yes').click();
    await expect(maths.getByTestId('mc.done')).toHaveText('Fertig um 08:00, Lukas Meier');
    await expect(maths.getByTestId('mc.missing')).toHaveText('fehlt');

    // The order is kept, also after a reload.
    await lukas.reload();
    await lukas.getByTestId('ds.date').fill('2026-11-02');
    await expect(lukas.getByTestId('ds.sort.module')).toHaveAttribute('aria-pressed', 'true');

    await server.quiesce();
    await petra.goto('/notifications');
    await expect(petra.getByTestId('shell.main')).toContainText('Noah Stucki');
    await expect(petra.getByTestId('shell.main')).toContainText(MATHS);
    const told = `Noah Stucki fehlt im Modul ${MATHS}`;
    expect(await noticesOf(petra, server)).toContain(told);
    for (const p of [andrea, family, lukas]) expect(await noticesOf(p, server)).not.toContain(told);
  });
});
