import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { describe, expect, it } from 'vitest';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import {
  GetCoachStatisticsResponse,
  GetEpochReportResponse,
  ReportChoice,
  ReportState,
  SaveReportChoiceRequest,
  SchoolStatistics,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { listsDictionary } from '../../../core/lists/lists.i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Unsaved } from '../../../core/unsaved';
import { epochsDictionary } from '../epochs.i18n';
import { CoachReportsPage } from './coach-reports.page';
import { ReportsApi } from './reports.api';
import { reportsDictionary } from './reports.i18n';

// *Auswertungen* of a coach (board CoachReports): an unsaved remark is asked for, the focus follows the panel, and the words are true.

const ENDED = ReportState.REPORT_STATE_ENDED;
const LEVELS = [
  { id: 'mittel', name: 'Mittelstufe' },
  { id: 'ober', name: 'Oberstufe' },
];

async function page(coachees = 2) {
  let hold: Promise<void> | undefined;
  const asked: string[] = [];
  let fails = false;
  const prints: boolean[] = [];
  let printed = true;
  /** What the page kept as the choice, and for which one each view was asked. */
  const kept: string[] = [];
  const own: (ReportChoice | undefined)[] = [];
  // The choice itself is the real one: only what goes over the wire is answered here.
  const answers = {
    printTarget: async (_student: string, print: boolean) => {
      prints.push(print);
      if (fails) throw new Error('offline');
      printed = print;
    },
    coach: async (_coach: string, epoch: string, year: boolean) => {
      asked.push(year ? 'year' : epoch);
      own.push(real.choice());
      if (fails) throw new Error('offline');
      await hold;
      return GetCoachStatisticsResponse.fromPartial({
        coach: { userId: 'lukas', name: 'Lukas Meier', coachees },
        coaches: [
          { userId: 'lukas', name: 'Lukas Meier', coachees, own: true },
          { userId: 'petra', name: 'Petra Lang', coachees: 11 },
        ],
        period: {
          yearId: 'y',
          epochId: year ? '' : epoch || 'e2',
          epochs: [
            { id: 'e1', number: 1 },
            { id: 'e2', number: 2 },
          ],
        },
        statistics: {
          state: ENDED,
          rows: ['Nora Keller', 'Jonas Flury'].slice(0, coachees).map((name, i) => ({
            studentId: `s${i}`,
            name,
            figures: { modules: 14, completedModules: 14, enrolledTenths: 205, completedTenths: 190 },
          })),
          summary: { students: coachees, withHours: coachees, averaged: coachees, averageCompletedTenths: 190 },
        },
        // Her coachees are in Spielhausen alone, on two levels: another site fits none of them and is all here.
        filter: {
          sites: [{ id: 'spiel', name: 'Spielhausen' }],
          levels: LEVELS,
          choice: { siteId: '', levelId: real.choice()?.levelId ?? '' },
          asked: real.choice() ?? { siteId: 'lern', coachUserId: 'petra' },
        },
      });
    },
    school: () =>
      Promise.resolve(
        SchoolStatistics.fromPartial({
          period: { yearId: 'y', epochId: 'e2', epochs: [{ id: 'e2', number: 2 }] },
          statistics: { state: ENDED, summary: { students: 0 } },
          filter: {
            sites: [
              { id: 'lern', name: 'Lernwil' },
              { id: 'spiel', name: 'Spielhausen' },
            ],
            levels: LEVELS,
            choice: real.choice(),
            asked: real.choice(),
          },
        }),
      ),
    epoch: () =>
      Promise.resolve(
        GetEpochReportResponse.fromPartial({
          report: { state: ENDED, printTarget: printed, target: { minTenths: 220, maxTenths: 240 } },
        }),
      ),
    year: () => Promise.resolve(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      {
        provide: NG_GO_RPC_CLIENT,
        useValue: {
          createTransport: () => ({
            request: (_service: unknown, _method: unknown, sent: SaveReportChoiceRequest) => {
              const { siteId, levelId, coachUserId } = sent.choice!;
              kept.push([siteId, levelId, coachUserId].join(' '));
              return of({});
            },
          }),
        },
      },
      provideRouter([]),
      { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap({}) } } },
      { provide: SessionStore, useValue: { view: signal(Role.ROLE_TEACHER) } },
    ],
  });
  let real!: ReportsApi;
  const useFactory = () => (real = Object.assign(new ReportsApi(), answers));
  TestBed.overrideComponent(CoachReportsPage, { set: { providers: [{ provide: ReportsApi, useFactory }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  await i18n.register('reports', reportsDictionary);
  await i18n.register('lists', listsDictionary);
  const fixture = TestBed.createComponent(CoachReportsPage);
  document.body.append(fixture.nativeElement as HTMLElement);
  const settle = async () => {
    for (let round = 0; round < 8; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  await settle();
  const root = fixture.nativeElement as HTMLElement;
  const all = (id: string) => [...root.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const at = (id: string) => all(id)[0];
  return {
    all,
    at,
    settle,
    kept,
    own,
    pick: async (id: string, value: string) => {
      const select = at(id) as HTMLSelectElement;
      select.value = value;
      select.dispatchEvent(new Event('change'));
      await settle();
    },
    reload: () => real.changes.update((n) => n + 1),
    leave: () => fixture.componentInstance.mayLeave(),
    hold: (p: Promise<void> | undefined) => (hold = p),
    asked,
    prints,
    fail: (now: boolean) => (fails = now),
    text: (id: string) => at(id)?.textContent?.replace(/\s+/g, ' ').trim(),
    click: async (id: string, n = 0) => (all(id)[n]!.click(), await settle()),
    type: async (text: string) => {
      const field = at('cr.remark') as HTMLTextAreaElement;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await settle();
    },
  };
}

describe('the statistics of a coach', () => {
  // UJ-17.S151: what fits none of her coachees may fit others.
  it('keeps the choice of the whole school whatever her own coachees make of it, and leaves them alone while it is shown', async () => {
    const p = await page();
    await p.click('cr.scope.school');
    const asked = p.own.length;
    await p.pick('lists.filter.site', 'lern');
    await p.pick('lists.filter.level', 'ober');
    p.reload();
    await p.settle();
    expect(p.own).toHaveLength(asked);
    expect(p.kept).toEqual(['lern  ', 'lern ober ']);
    // Her own view shows what applies to it, and takes nothing back.
    await p.click('cr.scope.group');
    expect(p.own.at(-1)).toMatchObject({ siteId: 'lern', levelId: 'ober' });
    expect(p.at('lists.filter.site')).toBeUndefined();
    expect((p.at('lists.filter.level') as HTMLSelectElement).value).toBe('ober');
    await p.pick('lists.filter.level', 'mittel');
    expect(p.kept.at(-1)).toBe('lern mittel ');
    await p.click('cr.scope.school');
    expect((p.at('lists.filter.site') as HTMLSelectElement).value).toBe('lern');
    expect((p.at('lists.filter.level') as HTMLSelectElement).value).toBe('mittel');
    expect(p.kept).toHaveLength(3);
  });

  it('changes one part of a choice of last time and keeps the parts that do not show in her own view', async () => {
    const p = await page();
    await p.pick('lists.filter.level', 'ober');
    expect(p.kept).toEqual(['lern ober petra']);
  });

  it('moves the focus into the opened panel and back to the name', async () => {
    const p = await page();
    await p.click('cr.row.name', 1);
    expect(document.activeElement).toBe(p.at('cr.detail.name'));
    expect(p.text('cr.detail.name')).toBe('Jonas Flury');
    await p.click('cr.back');
    expect(document.activeElement).toBe(p.all('cr.row.name')[1]);
  });

  it('opens a coachee right below her own row and closes her with the same click', async () => {
    const p = await page();
    await p.click('cr.row.name', 0);
    expect(p.at('cr.below').closest('tr')!.previousElementSibling).toBe(p.all('cr.row')[0]);
    await p.click('cr.row.name', 0);
    expect(p.all('cr.below')).toHaveLength(0);
    expect(document.activeElement).toBe(p.all('cr.row.name')[0]);
  });

  it('keeps whether the target is printed, and says when that was not saved', async () => {
    const p = await page();
    await p.click('cr.row.name');
    const box = () => p.at('cr.print.target') as HTMLInputElement;
    expect(box().checked).toBe(true);
    await p.click('cr.print.target');
    expect([p.prints, box().checked]).toEqual([[false], false]);
    p.fail(true);
    await p.click('cr.print.target');
    expect(p.text('cr.print.failed')).toContain('nicht gespeichert');
    expect(box().checked).toBe(false);
  });

  it('asks once when the person signs out or changes her view, and never holds a session that has ended', async () => {
    const p = await page();
    const unsaved = TestBed.inject(Unsaved);
    await p.click('cr.row.name');
    await p.type('Ein Satz');
    const staying = unsaved.mayLeave();
    await p.settle();
    await p.click('cr.ask.stay');
    expect(await staying).toBe(false);
    expect((p.at('cr.remark') as HTMLTextAreaElement).value).toBe('Ein Satz');
    const going = unsaved.mayLeave();
    await p.settle();
    await p.click('cr.ask.leave');
    expect(await going).toBe(true);
    // The guard of the route follows at once.
    expect(await p.leave()).toBe(true);
    expect(p.at('cr.ask')).toBeUndefined();
    await p.settle();
    await p.click('cr.row.name');
    await p.type('Noch ein Satz');
    unsaved.release();
    expect(await p.leave()).toBe(true);
  });

  it('asks before a typed remark goes: another coachee, a period, the school and another page', async () => {
    const p = await page();
    await p.click('cr.row.name');
    expect(await p.leave()).toBe(true);
    await p.type('Ein Satz');
    for (const [id, n] of [
      ['cr.row.name', 1],
      ['cr.back', 0],
      ['cr.view.year', 0],
      ['cr.epoch.1', 0],
      ['cr.scope.school', 0],
    ] as const) {
      await p.click(id, n);
      expect(p.text('cr.ask'), id).toContain('Die Bemerkung zu Nora Keller ist noch nicht gespeichert.');
      expect(document.activeElement, id).toBe(p.at('cr.ask.stay'));
      await p.click('cr.ask.stay');
      expect(p.at('cr.ask'), id).toBeUndefined();
      expect((p.at('cr.remark') as HTMLTextAreaElement).value, id).toBe('Ein Satz');
    }
    const leaving = p.leave();
    await p.settle();
    await p.click('cr.ask.leave');
    expect(await leaving).toBe(true);
    await p.click('cr.row.name', 1);
    await p.click('cr.ask.leave');
    expect(p.text('cr.detail.name')).toBe('Jonas Flury');
    expect((p.at('cr.remark') as HTMLTextAreaElement).value).toBe('');
  });

  it('changes the view together with the figures', async () => {
    const p = await page();
    let release: () => void = () => undefined;
    p.hold(new Promise<void>((r) => (release = r)));
    await p.click('cr.view.year');
    expect(p.text('cr.period')).toContain('Epoche 2');
    expect(p.at('rp.tile.average')!.textContent).not.toContain('pro Epoche');
    release();
    await p.settle();
    expect(p.at('rp.tile.average')!.textContent).toContain('pro Epoche');
  });

  it('takes the last click, also back to what still stands on the screen', async () => {
    const p = await page();
    let release: () => void = () => undefined;
    p.hold(new Promise<void>((r) => (release = r)));
    await p.click('cr.epoch.1');
    await p.click('cr.epoch.2');
    release();
    await p.settle();
    expect(p.asked).toEqual(['', 'e1', 'e2']);
    expect(p.text('cr.period')).toContain('Epoche 2');
    p.hold(new Promise<void>((r) => (release = r)));
    await p.click('cr.view.year');
    await p.click('cr.view.epoch');
    release();
    await p.settle();
    expect(p.text('cr.period')).toContain('Epoche 2');
    expect(p.at('cr.view.epoch')!.getAttribute('aria-pressed')).toBe('true');
  });

  it('goes back to the coach and the epoch on the screen when the figures did not load', async () => {
    const p = await page();
    const select = p.at('cr.coach') as HTMLSelectElement;
    p.fail(true);
    select.value = 'petra';
    select.dispatchEvent(new Event('change'));
    await p.settle();
    expect(p.at('cr.failed')).toBeDefined();
    expect(select.value).toBe('lukas');
    expect(p.text('cr.over')).toContain('Lukas Meier');
    // The epoch chosen before the view of the year stays, also over a year that did not load again.
    p.fail(false);
    await p.click('cr.epoch.1');
    await p.click('cr.view.year');
    p.fail(true);
    p.reload();
    await p.settle();
    p.fail(false);
    await p.click('cr.view.epoch');
    expect(p.text('cr.period')).toContain('Epoche 1');
  });

  it('writes one coachee in the singular', async () => {
    const p = await page(1);
    expect(p.text('cr.over')).toContain('1 Coachee von Lukas Meier');
  });
});
