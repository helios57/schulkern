import { TestBed } from '@angular/core/testing';
import { GuardianLink, NotTo } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { familyDictionary } from './family.i18n';
import { NoHandovers } from './no-handovers';
import { PickupApi } from './pickup.api';

// UJ-10.S50: the office notes whom a child is not handed over to.
describe('NoHandovers', () => {
  async function render(notTo: Partial<NotTo>[], refuse = false) {
    const sent: unknown[] = [];
    const answer = (x: unknown) => {
      sent.push(x);
      return refuse ? Promise.reject(new Error('x')) : Promise.resolve();
    };
    TestBed.configureTestingModule({ providers: [{ provide: PickupApi, useValue: { add: answer, remove: answer } }] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    await i18n.register('family', familyDictionary);
    vi.spyOn(console, 'warn').mockReturnValue();
    const fixture = TestBed.createComponent(NoHandovers);
    fixture.componentRef.setInput('studentId', 'mael');
    fixture.componentRef.setInput('notTo', notTo.map(NotTo.fromPartial));
    fixture.componentRef.setInput('guardians', [
      GuardianLink.fromPartial({ guardianId: 'g1', name: 'Reto Wyss' }),
      GuardianLink.fromPartial({ guardianId: 'g2', name: 'Sandra Wyss' }),
    ]);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="noHandover.${id}"]`)];
    const set = async (id: string, text: string) => {
      const field = all(id)[0] as HTMLInputElement;
      field.value = text;
      field.dispatchEvent(new Event(id === 'guardian' ? 'change' : 'input'));
      await fixture.whenStable();
    };
    const click = async (id: string) => {
      all(id)[0]!.click();
      for (let turn = 0; turn < 4; turn++) await fixture.whenStable();
    };
    return { sent, all, set, click, el };
  }

  it('notes a guardian without a note, or a name', async () => {
    const p = await render([{ id: 'n1', name: 'Reto Wyss' }]);
    expect(p.all('name').map((x) => x.textContent!.trim())).toEqual(['Nicht an Reto Wyss übergeben']);
    expect([...p.el.querySelectorAll('option')].map((o) => o.textContent)).toEqual(['Andere Person', 'Sandra Wyss']);
    expect((p.all('add')[0] as HTMLButtonElement).disabled).toBe(true);
    await p.set('person', ' Peter Muster ');
    await p.click('add');
    await p.set('guardian', 'g2');
    expect(p.all('person')).toHaveLength(0);
    await p.click('add');
    expect(p.sent).toEqual([
      { studentId: 'mael', guardianId: '', personName: 'Peter Muster' },
      { studentId: 'mael', guardianId: 'g2', personName: '' },
    ]);
  });

  it('removes a note, and says when a change was not saved', async () => {
    const p = await render([{ id: 'n1', name: 'Peter Muster' }], true);
    await p.click('remove');
    expect(p.sent).toEqual(['n1']);
    expect(p.all('failed')).toHaveLength(1);
  });
});
