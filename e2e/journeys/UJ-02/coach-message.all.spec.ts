import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { LEO, enrolWorld, onlyCoach } from '../../fixtures/enrol-rules';

// UJ-02.S103 (#423, features epochs and comm, boards Planner and Messages; REQ-CUST-ACAD-085): the parents write the coach a wish.

test.describe('UJ-02 the message to the coach', () => {
  test('from Leo’s read-only plan to a new message with Leo and his coach chosen @UJ-02.S103 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { mirjam, office } = await enrolWorld(server, mail, newPage);
    await withRpc(office, server, onlyCoach);
    await mirjam.goto('/plan');
    await expect(mirjam.getByTestId('plan.readonly')).toHaveText('Das Einschreiben macht der Coach.');
    await shot('UJ-02.S103', 'Planner', mirjam);
    await mirjam.getByTestId('plan.message').click();
    await expect(mirjam).toHaveURL(/\/post\/messages\/new/);
    await expect(mirjam.getByTestId('messages.form.child').locator('option:checked')).toContainText(LEO.firstName);
    await expect(mirjam.getByTestId('messages.form.to').locator('option:checked')).toContainText('Lukas Meier');
    await shot('UJ-02.S103', 'Messages', mirjam);
  });
});
