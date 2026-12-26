import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { CoachDeputy } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { CoachDeputies } from './coach-deputies';
import { peopleDictionary } from './people.i18n';

const day = (d: number) => ({ year: 2026, month: 11, day: d });
const petra = (change: Partial<CoachDeputy>) =>
  CoachDeputy.fromPartial({
    id: 'd',
    userId: 'petra',
    name: 'Petra Lang',
    firstDay: day(2),
    lastDay: day(13),
    ...change,
  });

// UJ-16.S95, S96, REQ-CUST-GOV-030: the line in the form says who will be told as the server does it (people.familyNews).
describe('who hears of a deputy', () => {
  async function render(deputies: CoachDeputy[]) {
    TestBed.configureTestingModule({
      providers: [
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}) } },
        { provide: SessionStore, useValue: { me: signal({ today: day(5) }) } },
      ],
    });
    await TestBed.inject(I18n).use('de-CH');
    await TestBed.inject(I18n).register('people', peopleDictionary);
    const fixture = TestBed.createComponent(CoachDeputies);
    fixture.componentRef.setInput('coach', { id: 'lukas', name: 'Lukas Meier' });
    fixture.componentRef.setInput('own', true);
    fixture.componentRef.setInput('deputies', deputies);
    fixture.componentRef.setInput('teachers', [{ id: 'petra', name: 'Petra Lang' }]);
    fixture.componentRef.setInput('coachees', [
      { id: 'leo', name: 'Leo Keller' },
      { id: 'mael', name: 'Mael Wyss' },
    ]);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const click = async (id: string, nth = 0) => {
      el.querySelectorAll<HTMLElement>(`[data-e2e="people.classes.deputy.${id}"]`)[nth]!.click();
      await fixture.whenStable();
    };
    const type = async (id: string, text: string) => {
      const field = el.querySelector<HTMLInputElement>(`[data-e2e="people.classes.deputy.${id}"]`)!;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await fixture.whenStable();
    };
    return {
      click,
      type,
      says: () => el.querySelector('sk-effect-line')!.textContent!.trim(),
      text: () => el.textContent!,
    };
  }
  const STAFF = 'Die Stellvertretung und die Schulleitung werden informiert';

  it('is nobody of the families for a new one, unless somebody says so', async () => {
    const { click, says } = await render([]);
    await click('add');
    expect(says()).toBe(`${STAFF}, die Familien nicht.`);
    await click('families');
    expect(says()).toBe('Die Stellvertretung, die Schulleitung und die Familien dieser Coachees werden informiert.');
  });

  it('is no family when the tick goes, and the family that loses its deputy when she goes out of it', async () => {
    const { click, says } = await render([petra({ tellFamilies: true, toldStudentIds: ['leo', 'mael'] })]);
    await click('change');
    expect(says()).toBe(`${STAFF}, dazu die Familien, für die sich etwas ändert.`);
    await click('families');
    expect(says()).toBe(`${STAFF}, die Familien nicht.`);
    await click('some');
    await click('coachee', 1);
    expect(says()).toContain(
      'nur jene davon, die von der Stellvertretung wussten und deren Kind sie nicht mehr oder weniger lang hat',
    );
  });

  it('is the family that was told of more days, when they get fewer without the tick', async () => {
    const { click, says, type } = await render([petra({ tellFamilies: false, toldStudentIds: ['leo'] })]);
    await click('change');
    expect(says()).toBe(`${STAFF}, die Familien nicht.`);
    await type('last', '10.11.2026');
    expect(says()).toContain('oder weniger lang hat');
  });

  it('is the family that was told, when a period that has not begun starts later, and not when somebody follows on whoever has begun', async () => {
    const { click, says, type } = await render([
      petra({ firstDay: day(10), lastDay: day(20), toldStudentIds: ['leo'] }),
      petra({ id: 'b', toldStudentIds: ['leo'] }),
    ]);
    await click('change');
    await type('first', '12.11.2026');
    expect(says()).toContain('oder weniger lang hat');
    await click('cancel');
    await click('change', 1);
    await type('first', '10.11.2026');
    expect(says()).toBe(`${STAFF}, die Familien nicht.`);
  });

  it('asks before the end with the families that were told, also when the tick is gone', async () => {
    const { click, text } = await render([petra({ tellFamilies: false, toldStudentIds: ['leo'] })]);
    await click('remove');
    expect(text()).toContain('Petra Lang, die Schulleitung und die Familien werden informiert.');
  });
});
