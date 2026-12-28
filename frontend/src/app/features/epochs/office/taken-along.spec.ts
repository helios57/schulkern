import { TestBed } from '@angular/core/testing';
import { ActivatedRoute } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  NotTakenReason,
  TakenChild,
  TakenOffering,
  TakenState,
} from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { I18n } from '../../../core/i18n/i18n';
import { ModulesApi } from '../teacher/modules.api';
import { EpochCopiesApi } from './epoch-copies.api';
import { EpochPreparers } from './epoch-preparers';
import { offeringLine, reasonText, split } from './taken-along';
import { TakenAlongPage } from './taken-along.page';

const t = (k: string, p?: Record<string, string | number>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const i18n = { t, locale: () => 'de-CH' } as unknown as I18n;
const child = (studentId: string, state: TakenState, more: Partial<TakenChild> = {}) =>
  TakenChild.fromPartial({ studentId, name: `Kind ${studentId}`, className: '5a', state, ...more });

// REQ-CUST-ACAD-104 (UJ-17.S217, E219): who comes along, who does not and why.
describe('the children taken along', () => {
  it('says why a child does not come along, the half-day by its name', () => {
    const half = child('a', TakenState.TAKEN_STATE_DROPPED, {
      reason: NotTakenReason.NOT_TAKEN_REASON_HALF_DAY,
      weekday: 1,
      afternoon: true,
    });
    expect(reasonText(i18n, half)).toBe('epochs.taken.reason.afternoon {"day":"Montag"}');
    expect(reasonText(i18n, { ...half, weekday: 5, afternoon: false })).toBe(
      'epochs.taken.reason.morning {"day":"Freitag"}',
    );
    expect(reasonText(i18n, child('b', TakenState.TAKEN_STATE_REMOVED))).toBe('epochs.taken.reason.removed');
    expect(reasonText(i18n, child('c', TakenState.TAKEN_STATE_LISTED))).toBe('');
    for (const reason of Object.values(NotTakenReason).filter((r): r is NotTakenReason => Number(r) > 0))
      expect(reasonText(i18n, child('d', TakenState.TAKEN_STATE_DROPPED, { reason, weekday: 1 }))).not.toBe('');
  });

  it('sorts the children and names time and teachers', () => {
    const got = split([
      child('a', TakenState.TAKEN_STATE_LISTED),
      child('b', TakenState.TAKEN_STATE_DROPPED),
      child('c', TakenState.TAKEN_STATE_ENROLLED),
    ]);
    expect([got.in.map((c) => c.studentId), got.out.map((c) => c.studentId)]).toEqual([['a', 'c'], ['b']]);
    const o = TakenOffering.fromPartial({ weekday: 1, startsAt: '13:30', endsAt: '14:30', teacherNames: ['A', 'B'] });
    expect(offeringLine(i18n, o)).toBe('modules.day.1 13:30–14:30 · A, B');
    expect(offeringLine(i18n, { ...o, weekday: 0 })).toBe('modules.offer.noFixedTime · A, B');
  });
});

describe('the pages of a copy', () => {
  const change = vi.fn();
  const savePreparers = vi.fn();
  let offerings: TakenOffering[];
  const api = {
    changes: () => 0,
    taken: () => Promise.resolve({ epochNumber: 4, offerings }),
    change,
    savePreparers,
  };

  beforeEach(() => {
    change.mockReset();
    savePreparers.mockReset();
    offerings = [
      TakenOffering.fromPartial({
        offeringId: 'o',
        title: 'Theater',
        canAdd: true,
        children: [child('a', TakenState.TAKEN_STATE_LISTED), child('b', TakenState.TAKEN_STATE_REMOVED)],
      }),
    ];
    TestBed.configureTestingModule({
      providers: [
        { provide: I18n, useValue: i18n },
        { provide: EpochCopiesApi, useValue: api },
        {
          provide: ModulesApi,
          useValue: {
            searchStudents: () => Promise.resolve([{ studentId: 'm', name: 'Mia Sommer', className: '4b' }]),
          },
        },
        { provide: ActivatedRoute, useValue: { snapshot: { paramMap: new Map([['epochId', 'e4']]) } } },
      ],
    });
  });

  it('takes a child out, and says why another cannot be added', async () => {
    const fixture = TestBed.createComponent(TakenAlongPage);
    const settle = async () => {
      for (let i = 0; i < 3; i++) {
        await fixture.whenStable();
        fixture.detectChanges();
      }
    };
    await settle();
    const el = fixture.nativeElement as HTMLElement;
    const at = (name: string) => el.querySelector<HTMLElement>(`[data-e2e="${name}"]`);
    change.mockResolvedValueOnce({ child: child('a', TakenState.TAKEN_STATE_REMOVED) });
    at('taken.remove')!.click();
    await settle();
    expect(change).toHaveBeenLastCalledWith('o', 'a', false);
    expect(at('taken.said')).toBeNull();
    at('taken.add')!.click();
    await settle();
    at('taken.add.search')!.dispatchEvent(new Event('input'));
    await settle();
    change.mockResolvedValueOnce({
      child: child('m', TakenState.TAKEN_STATE_DROPPED, { reason: NotTakenReason.NOT_TAKEN_REASON_CLASH }),
    });
    at('taken.add.pick')!.click();
    await settle();
    expect(at('taken.said')!.textContent).toContain('epochs.taken.reason.clash');
    change.mockRejectedValueOnce(new Error('offline'));
    at('taken.again')!.click();
    await settle();
    expect(at('taken.said')!.textContent).toContain('epochs.taken.notSaved');
  });

  it('names and removes who prepares epochs, the whole list at once', async () => {
    const petra = { userId: 'p', name: 'Petra Lang' };
    const lukas = { userId: 'l', name: 'Lukas Meier' };
    const fixture = TestBed.createComponent(EpochPreparers);
    fixture.componentRef.setInput('preparers', [petra]);
    fixture.componentRef.setInput('candidates', [lukas, petra]);
    fixture.componentRef.setInput('version', 3n);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    const add = el.querySelector<HTMLSelectElement>('[data-e2e="preparers.add"]')!;
    expect([...add.options].map((o) => o.value)).toEqual(['', 'l']);
    savePreparers.mockResolvedValueOnce({ preparers: [lukas, petra], rowVersion: 4n });
    add.value = 'l';
    add.dispatchEvent(new Event('change'));
    await fixture.whenStable();
    expect(savePreparers).toHaveBeenLastCalledWith(['p', 'l'], 3n);
    expect(el.querySelectorAll('[data-e2e="preparers.row"]')).toHaveLength(2);
    savePreparers.mockRejectedValueOnce(new Error('offline'));
    el.querySelector<HTMLElement>('[data-e2e="preparers.remove"]')!.click();
    await fixture.whenStable();
    expect(savePreparers).toHaveBeenLastCalledWith(['p'], 4n);
    expect(el.querySelector('[data-e2e="preparers.failed"]')!.textContent).toContain('setting.failed');
    // Somebody else saved in the meantime: she is told so, and the page reads the list again.
    const changed = vi.fn();
    fixture.componentInstance.changed.subscribe(changed);
    savePreparers.mockRejectedValueOnce(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    el.querySelector<HTMLElement>('[data-e2e="preparers.remove"]')!.click();
    await fixture.whenStable();
    expect(el.querySelector('[data-e2e="preparers.failed"]')!.textContent).toContain('epochs.prepare.stale');
    expect(changed).toHaveBeenCalledOnce();
  });
});
