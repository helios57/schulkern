import { AbsenceHalf } from '../../../frontend/src/gen/schulkern/absences/v1/absences';
import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import { PETRA } from '../../fixtures/lists';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { announceVisit } from '../../fixtures/missing';
import { planned, twoSites } from '../../fixtures/staff-plan';

// UJ-09.S101: the absences of a week at a glance (#521; REQ-CUST-SAFE-017, board AbsencesWeek). It needs the feature absences. The week is the one of
// Monday 2027-01-11; Petra Lang works at Lernwil in the upper school.

const day = (d: number) => ({ year: 2027, month: 1, day: d });

test.describe('UJ-09 the week of the absences', () => {
  test('Petra sees her level from Monday to Friday, with the visits, goes to the next week, and finds her choice again @UJ-09.S101 @phone', async ({
    page: petra,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, family] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await planned(karin, server, [{ name: 'Petra Lang', site: 'Lernwil', level: 'Orientierungsschule' }]);
    await announceVisit(karin, server, { firstName: 'Sara', lastName: 'Wenger' });
    await signInByLink(family, server, mail, 'erika.stucki@example.ch');
    await reportAbsent(family, server, { firstName: 'Noah', first: day(12), last: day(13) });
    await signInByLink(family, server, mail, 'katrin.widmer@example.ch');
    await reportAbsent(family, server, {
      firstName: 'Julia',
      first: day(14),
      half: AbsenceHalf.ABSENCE_HALF_MORNING,
    });
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto('/absences');
    await petra.getByTestId('absences.toWeek').click();
    await expect(petra).toHaveURL('/absences/week');
    await expect(petra.getByTestId('absences.week.title')).toHaveText('11.01.2027 – 15.01.2027');
    const days = petra.getByTestId('absences.week.day');
    const absent = petra.getByTestId('absences.week.absent');
    await expect(days).toHaveCount(5);
    // Her own level at first: Noah on two days, and Julia of the primary school not. Why they are away stands on the page of the day.
    await expect(absent).toHaveText([/Noah Stucki OS 7\/8, ganzer Tag/, /Noah Stucki OS 7\/8, ganzer Tag/]);
    await expect(days.nth(1).getByTestId('absences.week.absent')).toHaveCount(1);
    await expect(petra.getByTestId('shell.main')).not.toContainText('Krankheit');
    await petra.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
    await expect(days.nth(3).getByTestId('absences.week.absent')).toHaveText(/Julia Widmer 5\.\/6\. Klasse, Vormittag/);
    await expect(days.nth(1).getByTestId('absences.week.visit')).toContainText('Sara Wenger');
    await shot('UJ-09.S101', 'AbsencesWeek', petra);
    await petra.reload();
    await expect(days.nth(3).getByTestId('absences.week.absent')).toHaveCount(1);
    await petra.getByTestId('absences.week.after').click();
    await expect(petra.getByTestId('absences.week.title')).toHaveText('18.01.2027 – 22.01.2027');
    await expect(absent).toHaveCount(0);
    await petra.getByTestId('absences.week.now').click();
    await expect(petra.getByTestId('absences.week.title')).toHaveText('11.01.2027 – 15.01.2027');
    await days.nth(1).getByTestId('absences.week.open').click();
    await expect(petra).toHaveURL('/absences?day=2027-01-12');
    await expect(petra.getByTestId('absences.item.title')).toHaveText('Noah Stucki');
  });
});
