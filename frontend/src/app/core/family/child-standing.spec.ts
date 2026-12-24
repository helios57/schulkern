import { TestBed } from '@angular/core/testing';
import { MyChild } from '../../../gen/schulkern/core/v1/family';
import { I18n } from '../i18n/i18n';
import { ChildStanding } from './child-standing';
import { familyDictionary } from './family.i18n';

// UJ-10.S2, S3, S52: what a guardian's rights mean for one child on her start page.

describe('ChildStanding', () => {
  async function render(child: Parameters<typeof MyChild.fromPartial>[0]) {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('family', familyDictionary);
    const fixture = TestBed.createComponent(ChildStanding);
    const set = async (c: Parameters<typeof MyChild.fromPartial>[0]) => {
      fixture.componentRef.setInput('child', MyChild.fromPartial({ studentId: 'lina', firstName: 'Lina', ...c }));
      await fixture.whenStable();
    };
    fixture.componentRef.setInput('holidays', {
      name: 'Sportferien',
      first: { year: 2027, month: 2, day: 6 },
      last: { year: 2027, month: 2, day: 14 },
    });
    await set(child);
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll(`[data-e2e="${id}"]`)].map((x) => x.textContent!.trim());
    return { set, all, text: () => el.textContent!.replace(/\s+/g, ' ').trim() };
  }

  it('says nothing to a guardian whose rights are the usual ones', async () => {
    const { text } = await render({ rights: { custody: true, academicView: true } });
    expect(text()).toBe('');
  });

  it('gives somebody who only collects the child today, tomorrow and the holidays', async () => {
    const { all } = await render({
      rights: { pickup: true },
      days: [{ morning: true, afternoon: true }, { morning: true }],
    });
    expect(all('family.collect')).toEqual(['Du darfst Lina abholen']);
    expect(all('family.day')).toEqual(['Schule am Vormittag und am Nachmittag', 'Schule am Vormittag']);
    expect(all('family.holidays')).toEqual(['Sportferien 06.02.2027–14.02.2027']);
    expect(all('family.askSchool')).toEqual([]);
  });

  it('names the days without school and with the afternoon alone', async () => {
    const { all } = await render({ rights: { pickup: true }, days: [{ afternoon: true }, {}] });
    expect(all('family.day')).toEqual(['Schule am Nachmittag', 'keine Schule']);
  });

  it('sends her to the telephone without saying why, and never says that she may collect the child', async () => {
    const { all, text } = await render({ rights: { custody: true, pickup: true }, askSchool: true });
    expect(all('family.askSchool')).toEqual([
      'Wann und wo Lina ist, sagt dir die Schule am Telefon: Stundenplan, Bus, Hort und Abholung.',
    ]);
    expect(all('family.collect')).toEqual([]);
    expect(text()).not.toMatch(/Abholverbot|KESB|Entscheid/);
  });

  it('shows a change of the rights, and marks one that came while the page was open', async () => {
    const before = { custody: true, billing: true };
    const { all, set } = await render({ rights: before });
    expect(all('family.rights')).toHaveLength(0);
    const changed = {
      rights: { billing: true, infoOnly: true },
      rightsBefore: before,
      rightsSince: { year: 2027, month: 1, day: 11 },
      infoOnly: true,
    };
    await set(changed);
    expect(all('family.justChanged')[0]).toContain('Deine Rechte für Lina haben sich soeben geändert.');
    expect(all('family.rights.before')).toEqual(['Sorgerecht, Rechnungen']);
    expect(all('family.rights.now')).toEqual(['Rechnungen, Nur Information']);
    expect(all('family.rights.infoOnly')).toHaveLength(1);
    // Another child on the same card is no change.
    await set({ ...changed, studentId: 'elin', rights: { custody: true } });
    expect(all('family.justChanged')).toEqual([]);
  });

  it('writes no rights as a word', async () => {
    const { all } = await render({
      rights: {},
      rightsBefore: { pickup: true },
      rightsSince: { year: 2027, month: 1, day: 11 },
    });
    expect(all('family.rights.now')).toEqual(['keine']);
  });
});
