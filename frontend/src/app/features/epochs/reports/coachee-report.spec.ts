import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import {
  CoachRemark,
  EpochReport,
  GetEpochReportResponse,
  ReportState,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { CoacheeReport } from './coachee-report';
import { ReportsApi } from './reports.api';
import { reportsDictionary } from './reports.i18n';
import type { PersonRow } from './statistics';

// The remark of the coach (UJ-16.S16, E9): nothing somebody typed is lost, and an answer never lands on another coachee.

const row = (id: string): PersonRow => ({
  id,
  name: id === 'n' ? 'Nora Keller' : 'Mael Wyss',
  className: 'OS 7/8',
  coach: '',
  target: '',
  enrolled: '',
  completed: '',
  beside: '',
  not: '',
  withdrawn: '',
  stand: { key: 'reports.standing.reached', tone: 'ok', icon: 'check' } as PersonRow['stand'],
  track: 0,
  fill: 0,
  tick: undefined,
});

/** A server that holds one remark per student and answers a save when the test says so. */
async function open() {
  const held: Record<string, CoachRemark | undefined> = {};
  const answers: (() => void)[] = [];
  const changes = signal(0);
  let version = 0n;
  const write = (student: string, text: string) =>
    (held[student] = CoachRemark.fromPartial({ text, byName: 'Lukas Meier', version: ++version }));
  const api = {
    changes,
    epoch: (student: string) =>
      Promise.resolve(
        GetEpochReportResponse.fromPartial({
          report: EpochReport.fromPartial({ state: ReportState.REPORT_STATE_ENDED, remark: held[student] }),
        }),
      ),
    setRemark: async (_key: string, student: string, _epoch: string, text: string, seen: bigint) => {
      const stale = (held[student]?.version ?? 0n) !== seen;
      const saved = stale ? undefined : write(student, text);
      await new Promise<void>((r) => answers.push(r));
      if (stale) throw new GrpcError(GrpcStatus.ABORTED, 'stale');
      return saved;
    },
  };
  TestBed.configureTestingModule({ providers: [provideRouter([]), { provide: ReportsApi, useValue: api }] });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  await i18n.register('reports', reportsDictionary);
  const fixture = TestBed.createComponent(CoacheeReport);
  const show = (id: string) => fixture.componentRef.setInput('row', row(id));
  show('n');
  fixture.componentRef.setInput('year', false);
  fixture.componentRef.setInput('epochId', 'e2');
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  const at = (id: string) => (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  const field = () => at('cr.remark') as HTMLTextAreaElement;
  await settle();
  return {
    held,
    write,
    at,
    field,
    settle,
    type: async (text: string) => {
      field().value = text;
      field().dispatchEvent(new Event('input'));
      await settle();
    },
    click: async (id: string) => {
      at(id)!.click();
      await settle();
    },
    answer: async () => {
      answers.shift()!();
      await settle();
    },
    show: async (id: string) => {
      show(id);
      await settle();
    },
    live: async () => {
      changes.update((n) => n + 1);
      await settle();
    },
  };
}

describe('the remark of a coach', () => {
  it('keeps what was typed while the save ran, also over a live load, and saves it next', async () => {
    const p = await open();
    await p.type('Gut');
    await p.click('cr.remark.save');
    await p.type('Gut gemacht');
    await p.answer();
    expect(p.at('cr.remark.status')!.textContent).toContain('noch nicht gespeichert');
    await p.live();
    expect(p.field().value).toBe('Gut gemacht');
    await p.click('cr.remark.save');
    await p.answer();
    expect(p.held['n']!.text).toBe('Gut gemacht');
    expect(p.at('draft.conflict')).toBeNull();
    expect(p.at('cr.remark.status')!.textContent!.trim()).toBe('Gespeichert.');
  });

  it('shows the remark somebody else saved meanwhile beside the typed one: hers is saved or the other taken', async () => {
    const p = await open();
    await p.type('Mein Text');
    p.write('n', 'Von der Schulleitung');
    await p.live();
    expect(p.field().value).toBe('Mein Text');
    await p.click('cr.remark.save');
    await p.answer();
    expect(p.at('draft.other')!.textContent!.trim()).toBe('Von der Schulleitung');
    expect(p.field().value).toBe('Mein Text');
    expect((p.at('cr.remark.save') as HTMLButtonElement).disabled).toBe(true);
    await p.click('draft.keep');
    await p.answer();
    expect(p.held['n']!.text).toBe('Mein Text');
    expect(p.at('draft.conflict')).toBeNull();

    await p.type('Noch ein Text');
    p.write('n', 'Wieder die Schulleitung');
    await p.click('cr.remark.save');
    await p.answer();
    await p.click('draft.take');
    expect(p.field().value).toBe('Wieder die Schulleitung');
    expect(p.held['n']!.text).toBe('Wieder die Schulleitung');
  });

  it('never shows the answer of a save on another coachee', async () => {
    const p = await open();
    await p.type('Für Nora');
    await p.click('cr.remark.save');
    await p.show('m');
    await p.type('Für Mael');
    await p.answer();
    expect(p.field().value).toBe('Für Mael');
    expect(p.at('cr.remark.by')).toBeNull();
    await p.click('cr.remark.save');
    await p.answer();
    expect([p.held['n']!.text, p.held['m']!.text]).toEqual(['Für Nora', 'Für Mael']);
  });
});
