import { expect, test } from '../../fixtures';
import { confirmAnother, holzWorld } from '../../fixtures/exports';

// UJ-16.S9: the participant list of an offering (slice 2E.1, feature epochs, board TeacherModule). Lukas Meier teaches Holzwerkstatt II
// (Tue 13:30-15:45, Werkraum, 2 WS, at most 12): ten students hold a place, an eleventh is confirmed while his page is open.

test.describe('UJ-16 participant list', () => {
  test('Teilnehmende: the header, the list with class and coach that grows live, and no file but the control sheet @UJ-16.S9 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 10);
    await w.lukas.goto(`/modules/offering/${w.offering}`);
    await expect(w.lukas.getByTestId('tm.over')).toHaveText('Epoche 2 · Di 13:30–15:45 · Werkraum · 2 WS');
    await expect(w.lukas.getByTestId('tm.places')).toHaveText('10 von 12');
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(10);

    // Meanwhile a student is confirmed: the list grows without a reload.
    const eleventh = await confirmAnother(server, w);
    await expect(w.lukas.getByTestId('tm.places')).toHaveText('11 von 12');
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(11);
    await expect(w.lukas.getByTestId('tm.participant.name').filter({ hasText: eleventh.name })).toHaveCount(1);
    for (const s of w.enrolled) {
      const row = w.lukas
        .getByTestId('tm.participant')
        .filter({ has: w.lukas.getByTestId('tm.participant.name').getByText(s.name, { exact: true }) });
      await expect(row.getByTestId('tm.participant.class')).toHaveText(s.class);
      await expect(row.getByTestId('tm.participant.coach')).toHaveText(s.coach);
    }
    await expect(w.lukas.getByTestId('list.control')).toHaveText('Kontrollblatt als PDF');
    await shot('UJ-16.S9', 'TeacherModule', w.lukas);
  });
});
