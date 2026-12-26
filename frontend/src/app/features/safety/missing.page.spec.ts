import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { EvacuationState } from '../../../gen/schulkern/safety/v1/evacuation';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { MissingCase, MissingSource } from '../../../gen/schulkern/safety/v1/missing';
import { I18n } from '../../core/i18n/i18n';
import { attendanceDictionary } from './attendance.i18n';
import { missingDictionary } from './missing.i18n';
import { MissingApi } from './missing.api';
import { MissingPage } from './missing.page';

// UJ-09.S1: the calls about a missing child, one after the other, while the answers of the server come late.
describe('MissingPage', () => {
  /** The page of Leo's case, whose server answers when the test says so. */
  async function open(more: Partial<MissingCase> = {}) {
    const calls: { sent: [name: string, reached: boolean, note: string]; done: () => void; fail: () => void }[] = [];
    const loads: (() => void)[] = [];
    const decided: [id: string, here: boolean][] = [];
    const missing = MissingCase.fromPartial({
      id: 'c',
      fullName: 'Leo Keller',
      firstName: 'Leo',
      source: MissingSource.MISSING_SOURCE_ROLL_CALL,
      ...more,
      numbers: ['Mirjam Keller', 'Ruth Keller'].map((name) => ({ name, phone: '+41790001122' })),
    });
    const api = {
      changes: signal(0),
      get: () => new Promise<MissingCase>((done) => loads.push(() => done(missing))),
      decide: (c: MissingCase, here: boolean) => (decided.push([c.id, here]), Promise.resolve()),
      call: (_: string, ...sent: [string, boolean, string]) =>
        new Promise<void>((done, fail) => calls.push({ sent, done, fail: () => fail(new Error('no network')) })),
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: MissingApi, useValue: api },
        { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'c' })) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('missing', missingDictionary);
    await i18n.register('attendance', attendanceDictionary);
    const fixture = TestBed.createComponent(MissingPage);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let i = 0; i < 6; i++) await fixture.whenStable();
    };
    const all = <T extends HTMLElement = HTMLButtonElement>(id: string) => [
      ...el.querySelectorAll<T>(`[data-e2e="${id}"]`),
    ];
    const fields = () => all<HTMLInputElement>('missing.call.said');
    const type = (field: HTMLInputElement, text: string) => {
      field.value = text;
      field.dispatchEvent(new Event('input'));
    };
    const click = async (id: string, n = 0) => {
      all(id)[n]!.click();
      await settle();
    };
    await settle();
    loads.shift()!();
    await settle();
    return { decided, calls, loads, settle, all, fields, type, click };
  }

  it('keeps the form of the next call, whatever of the last one arrives late', async () => {
    const { calls, loads, settle, all, fields, type, click } = await open();
    await click('missing.call.open');
    await click('missing.call.missed');
    calls[0]!.done();
    await settle();
    // The call to Mirjam is stored, the case is still loading. She opens the call to Ruth and types before the page is drawn again.
    all('missing.call.open').at(-1)!.click();
    for (const field of fields()) type(field, 'k');
    await settle();
    loads.shift()!();
    await settle();
    expect(fields()).toHaveLength(1);
    type(fields()[0]!, 'krank');
    await click('missing.call.reached');
    calls[1]!.done();
    await settle();
    expect(calls.map((c) => c.sent)).toEqual([
      ['Mirjam Keller', false, ''],
      ['Ruth Keller', true, 'krank'],
    ]);
    expect(fields()).toHaveLength(0);
  });

  it('shows what everybody said, and lets somebody decide between two who contradict each other', async () => {
    const { decided, loads, settle, all, click } = await open({
      decidePart: DayPart.DAY_PART_MORNING,
      said: [
        { id: '', state: EvacuationState.EVACUATION_STATE_PRESENT, by: 'Daniel Ryser', clock: '08:14' },
        { id: '', state: EvacuationState.EVACUATION_STATE_MISSING, by: 'Petra Lang', clock: '08:15' },
      ],
    });
    expect(all('missing.tick').map((x) => x.textContent!.trim())).toEqual([
      'Daniel Ryser, um 08:14: ist da',
      'Petra Lang, um 08:15: fehlt',
    ]);
    await click('missing.decide.lacks');
    loads.shift()!();
    await settle();
    await click('missing.decide.here');
    expect(decided).toEqual([
      ['c', false],
      ['c', true],
    ]);
  });

  it('gives the form back with its text when the call was not stored, and opens no other one meanwhile', async () => {
    const { calls, settle, all, fields, type, click } = await open();
    await click('missing.call.open');
    type(fields()[0]!, 'ruft zurück');
    await click('missing.call.reached');
    expect(fields()).toHaveLength(0);
    expect(all('missing.call.open').map((b) => b.disabled)).toEqual([true, true]);
    calls[0]!.fail();
    await settle();
    expect(fields().map((f) => f.value)).toEqual(['ruft zurück']);
  });
});
