import { checkCalendar, draftOf, holidayDates, yearDates, yearLabel } from './calendar';

const d = (year: number, month: number, day: number) => ({ year, month, day });

describe('the school calendar', () => {
  it('shows a single day once, a range within a year short, and a range across years in full', () => {
    expect(holidayDates({ name: 'Pfingstmontag', firstDay: d(2027, 5, 17), lastDay: d(2027, 5, 17) })).toBe(
      '17.05.2027',
    );
    expect(holidayDates({ name: 'Herbstferien', firstDay: d(2026, 10, 12), lastDay: d(2026, 10, 23) })).toBe(
      '12.10.–23.10.2026',
    );
    expect(holidayDates({ name: 'Weihnachtsferien', firstDay: d(2026, 12, 21), lastDay: d(2027, 1, 1) })).toBe(
      '21.12.2026–01.01.2027',
    );
    expect(holidayDates({ name: 'Leer', firstDay: undefined, lastDay: undefined })).toBe('');
    const year = { yearId: 'y1', firstDay: d(2026, 8, 17), lastDay: d(2027, 7, 2), holidays: [], released: true };
    expect(yearLabel(year)).toBe('2026/27');
    expect(yearDates(year)).toBe('17.08.2026–02.07.2027');
    expect(yearLabel(undefined)).toBe('');
    expect(yearDates(undefined)).toBe('');
  });

  it('round-trips the saved calendar through the form: a single day has no "Bis"', () => {
    const draft = draftOf({
      yearId: 'y1',
      firstDay: d(2026, 8, 17),
      lastDay: d(2027, 7, 2),
      holidays: [{ name: 'Pfingstmontag', firstDay: d(2027, 5, 17), lastDay: d(2027, 5, 17) }],
      released: true,
    });
    expect(draft).toEqual({
      yearId: 'y1',
      from: '17.08.2026',
      to: '02.07.2027',
      holidays: [{ id: 1, name: 'Pfingstmontag', from: '17.05.2027', to: '' }],
    });
    expect(draftOf(undefined)).toEqual({ yearId: '', from: '', to: '', holidays: [] });
    expect(
      draftOf({ yearId: 'y1', firstDay: undefined, lastDay: undefined, holidays: [], released: true }).yearId,
    ).toBe('y1');
  });

  it('leaves out entries without a name or a date, sorts by date and refuses dates that are no days', () => {
    const { errors, calendar } = checkCalendar({
      yearId: 'y1',
      from: '17.08.2026',
      to: '2.7.2027',
      holidays: [
        { id: 1, name: 'Sommerferien', from: '05.07.2027', to: '13.08.2027' },
        { id: 2, name: ' Schulentwicklungstag ', from: '13.11.2026', to: '' },
        { id: 3, name: '', from: '20.11.2026', to: '' },
        { id: 4, name: 'Ohne Datum', from: '', to: '' },
        { id: 5, name: 'Rückwärts', from: '04.06.2027', to: '01.06.2027' },
      ],
    });
    expect(errors).toEqual({ holidays: {} });
    expect(calendar!.lastDay).toEqual(d(2027, 7, 2));
    expect(calendar!.yearId).toBe('y1');
    expect(calendar!.holidays.map((h) => [h.name, h.firstDay, h.lastDay])).toEqual([
      ['Schulentwicklungstag', d(2026, 11, 13), d(2026, 11, 13)],
      ['Rückwärts', d(2027, 6, 4), d(2027, 6, 4)],
      ['Sommerferien', d(2027, 7, 5), d(2027, 8, 13)],
    ]);

    const bad = checkCalendar({
      yearId: '',
      from: '31.02.2026',
      to: '',
      holidays: [{ id: 7, name: 'X', from: '1.13.2027', to: 'morgen' }],
    });
    expect(bad.calendar).toBeUndefined();
    expect(bad.errors).toEqual({
      from: 'settings.error.date',
      to: 'settings.error.date',
      holidays: { 7: { from: 'settings.error.date', to: 'settings.error.date' } },
    });
    expect(checkCalendar({ yearId: '', from: '02.07.2027', to: '17.08.2026', holidays: [] }).errors.to).toBe(
      'settings.error.yearOrder',
    );
  });
});
