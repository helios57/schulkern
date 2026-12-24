import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of, throwError } from 'rxjs';
import { ListFamilyChangesResponse } from '../../../gen/schulkern/core/v1/family_changes';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { EventStream } from '../rpc/events';
import { FamilyChangesPage } from './family-changes.page';
import { familyDictionary } from './family.i18n';

// UJ-10.S3: finance checks the contract of a guardian whose rights changed.
describe('FamilyChangesPage', () => {
  it('names whose rights changed and since when, never why, and follows another person live', async () => {
    const open = {
      id: 'c1',
      studentName: 'Mael Wyss',
      guardianName: 'Reto Wyss',
      changedOn: { year: 2027, month: 1, day: 11 },
    };
    const done = { ...open, doneAt: new Date('2027-01-12T08:15:00Z'), doneByName: 'Thomas Frei' };
    const store = { contracts: [open] as object[], away: true };
    const sent: Record<string, unknown>[] = [];
    const live = new Subject<unknown>();
    const transport = {
      request: (_service: unknown, method: { name: string }, request: Record<string, unknown>) => {
        if (method.name === 'ListFamilyChanges')
          return of(ListFamilyChangesResponse.fromPartial({ contracts: store.contracts }));
        sent.push(request);
        return store.away ? throwError(() => new Error('away')) : of({});
      },
    };
    TestBed.configureTestingModule({
      providers: [
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: EventStream, useValue: { of: () => live, snapshots: new Subject() } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    await i18n.register('family', familyDictionary);
    const fixture = TestBed.createComponent(FamilyChangesPage);
    fixture.autoDetectChanges();
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="familyChanges.${id}"]`);
    expect(at('contract.title')!.textContent).toContain('Mael Wyss');
    expect(at('contract.what')!.textContent).toContain('Reto Wyss');
    expect(at('contract.what')!.textContent).toContain('11.01.2027');
    // Not saved: the entry stays open and says so.
    at('contract.done')!.click();
    await settle();
    expect(el.querySelector('[role="alert"]')!.textContent).toContain('Nicht gespeichert');
    expect(at('contract.done')).not.toBeNull();
    // Somebody else did it meanwhile.
    store.contracts = [done];
    live.next({});
    await settle();
    expect(at('contract.done')).toBeNull();
    expect(at('contract')!.textContent).toContain('Thomas Frei');
    expect(sent.map((r) => r['checkId'])).toEqual(['c1']);
    store.contracts = [];
    live.next({});
    await settle();
    expect(at('empty')).not.toBeNull();
  });
});
