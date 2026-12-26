import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of, throwError } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import {
  PlanOverviewChild,
  PlanOverviewChoice,
  PlanOverviewHead,
} from '../../../../gen/schulkern/epochs/v1/plan_overview';
import { SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { I18n } from '../../../core/i18n/i18n';
import { listsDictionary } from '../../../core/lists/lists.i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { planDictionary } from '../plan/plan.i18n';
import { epochsDictionary } from '../epochs.i18n';
import { PlanOverviewSetting } from '../office/plan-overview-setting';
import { modulesDictionary } from '../teacher/modules.i18n';
import { PlanOverviewApi } from './plan-overview.api';
import { PlanOverviewPage } from './plan-overview.page';

const NOTHING = { siteId: '', levelId: '', coachUserId: '', classId: '' };

/** Nora: two windows in the morning, a lunch hour of her own and one window in the afternoon. */
const nora = PlanOverviewChild.fromPartial({
  studentId: 'nora',
  name: 'Nora K.',
  coachName: 'Lukas Meier',
  className: 'OS 7/8',
  week: {
    columns: [
      { position: 1, startsAt: '08:30', endsAt: '09:30' },
      { position: 2, startsAt: '09:45', endsAt: '10:45' },
      { position: 0, startsAt: '12:15', endsAt: '13:15' },
      { position: 3, startsAt: '13:30', endsAt: '14:30' },
    ],
    morning: 2,
    days: [
      {
        weekday: 1,
        cells: [
          { window: true, free: true },
          { window: true, entries: [{ title: 'Mathe', gridName: 'Atelier', startsAt: '09:50', endsAt: '10:40' }] },
          { window: true, entries: [{ title: 'Theater', startsAt: '12:15', endsAt: '13:15' }] },
          { window: true, absent: true },
        ],
      },
      {
        weekday: 2,
        cells: [
          { window: true, startsAt: '08:45', endsAt: '09:45', fixedLabel: 'Coaching' },
          {
            window: true,
            free: true,
            entries: [{ title: 'Robotik', status: EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED, trial: true }],
          },
          { window: false },
          {
            window: true,
            entries: [
              { title: 'Herbarium', selfState: SelfModuleState.SELF_MODULE_STATE_PROPOSED },
              { title: 'Coaching', onceOn: { year: 2027, month: 1, day: 12 } },
            ],
          },
        ],
      },
    ],
    unplaced: [
      { title: 'Zeichnen', gridName: 'Atelier', offeringId: 'z' },
      { title: 'Chor', status: EnrolmentStatus.ENROLMENT_STATUS_PENDING },
    ],
  },
});
const leo = PlanOverviewChild.fromPartial({ studentId: 'leo', name: 'Leo K.', className: '3./4. Klasse' });

// REQ-CUST-ACAD-091; UJ-16.S81 to S84, E81.
describe('the overview of the week plans', () => {
  async function render(o: { role?: Role; readable?: number; own?: string } = {}) {
    const calls: { reads: unknown[]; kept: unknown[]; pdfs: unknown[] } = { reads: [], kept: [], pdfs: [] };
    let refuse = false;
    const own = o.own ?? 'lukas';
    const live = { plans: new Subject<string>(), offerings: new Subject<string>() };
    let gone = false;
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SessionStore, useValue: { view: signal(o.role ?? Role.ROLE_TEACHER) } },
        {
          provide: PlanOverviewApi,
          useValue: {
            changes: signal(0),
            ...live,
            read: (epochId: string, choice?: PlanOverviewChoice, ids: string[] = []) => {
              calls.reads.push(ids.length ? [epochId, choice, ids] : [epochId, choice]);
              if (refuse) return Promise.reject(new Error('offline'));
              const head = PlanOverviewHead.fromPartial({
                epoch: { id: epochId || 'e2', number: 2 },
                epochs: [{ epoch: { id: 'e2', number: 2 } }, { epoch: { id: 'e3', number: 3 } }],
                // Nobody of the Oberstufe is in Lernwil: that part is all.
                choice: choice
                  ? { ...choice, levelId: choice.siteId === 's1' && choice.levelId === 'o' ? '' : choice.levelId }
                  : { ...NOTHING, coachUserId: own },
                sites: [
                  { id: 's1', name: 'Lernwil' },
                  { id: 's2', name: 'Spielhausen' },
                ],
                levels: [
                  { id: 'm', name: 'Mittelstufe' },
                  { id: 'o', name: 'Oberstufe' },
                ],
                coaches: [
                  { id: 'lukas', name: 'Lukas Meier' },
                  { id: 'ruth', name: 'Ruth Ammann' },
                ],
                classes: [{ id: 'c', name: 'OS 7/8' }],
                ownCoachId: own,
                withoutOverview: ['Mittelstufe'],
                readable: o.readable ?? 2,
              });
              const all = o.readable === 0 ? [] : gone ? [leo] : [nora, leo];
              return Promise.resolve({ head, children: all.filter((c) => !ids.length || ids.includes(c.studentId)) });
            },
            keep: (choice: PlanOverviewChoice) => {
              calls.kept.push(choice);
              return refuse ? Promise.reject(new Error('offline')) : Promise.resolve();
            },
            pdf: (...args: unknown[]) => {
              calls.pdfs.push(args);
              return Promise.reject(new Error('no file in this test'));
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    await i18n.register('modules', modulesDictionary);
    await i18n.register('plan', planDictionary);
    await i18n.register('lists', listsDictionary);
    const fixture = TestBed.createComponent(PlanOverviewPage);
    document.body.append(fixture.nativeElement);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string, root: ParentNode = el) => [...root.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const text = (id: string, root?: ParentNode) =>
      all(id, root).map((e) => e.textContent!.replace(/\s+/g, ' ').trim());
    const act = async (target: HTMLElement, value?: string) => {
      if (value === undefined) target.click();
      else {
        (target as HTMLSelectElement).value = value;
        target.dispatchEvent(new Event('change'));
      }
      await fixture.whenStable();
    };
    return {
      all,
      text,
      act,
      calls,
      live,
      settle: () => fixture.whenStable(),
      refuse: (is: boolean) => (refuse = is),
      leaves: () => (gone = true),
    };
  }

  it('draws a line for each day with what stands in each window', async () => {
    const p = await render();
    expect(p.calls.reads).toEqual([['', undefined]]);
    expect(p.text('overview.child.open')).toEqual(['Nora K.', 'Leo K.']);
    expect(p.text('overview.child.about')).toEqual(['Lukas Meier · OS 7/8', 'Ohne Coach · 3./4. Klasse']);
    // The column says its times, also when a day has another one, which says its own.
    expect(p.text('overview.column')).toEqual(['1 08:30–09:30', '2 09:45–10:45', '12:15–13:15', '3 13:30–14:30']);
    const [monday, tuesday] = p.all('overview.day');
    expect(p.text('overview.cell', monday)).toEqual([
      'frei',
      'Mathe 09:50–10:40 Atelier',
      'Theater 12:15–13:15',
      'nicht da',
    ]);
    expect(p.text('overview.cell', tuesday)).toEqual([
      '08:45–09:45 Coaching',
      'frei Robotik Schnuppern · Warteliste',
      '',
      'Herbarium Vorgeschlagen Coaching einmal am 12.01.2027',
    ]);
    expect(p.all('overview.cell', monday).map((c) => c.classList.contains('sk-po-noon'))).toEqual([
      false,
      false,
      true,
      false,
    ]);
    expect(p.all('overview.entry')[0]!.classList).toContain('sk-po-other');
    expect(p.text('overview.unplaced')).toEqual(['Ohne feste Zeit: Zeichnen Atelier Chor wartet auf Entscheid']);
    expect(p.all('overview.entry', p.all('overview.unplaced')[0])[0]!.classList).toContain('sk-po-other');
    // A level without the overview has the child, not her week.
    expect(p.all('overview.week')).toHaveLength(1);
    expect(p.text('overview.without')[0]).toContain('Mittelstufe');
    expect(p.all('overview.child.open')[0]!.getAttribute('href')).toBe('/coachees?student=nora&epoch=e2');
  });

  it('keeps each choice, and two in a row belong together', async () => {
    const p = await render();
    expect(p.all('overview.mine')[0]!.getAttribute('aria-pressed')).toBe('true');
    void p.act(p.all('overview.coach')[0]!, 'ruth');
    await p.act(p.all('lists.filter.site')[0]!, 's2');
    const ruth = { ...NOTHING, coachUserId: 'ruth' };
    expect(p.calls.kept).toEqual([ruth, { ...ruth, siteId: 's2' }]);
    expect(p.calls.reads.at(-1)).toEqual(['', { ...ruth, siteId: 's2' }]);
    await p.act(p.all('lists.filter.level')[0]!, 'o');
    await p.act(p.all('overview.class')[0]!, 'c');
    expect(p.calls.kept.at(-1)).toEqual({ siteId: 's2', levelId: 'o', coachUserId: 'ruth', classId: 'c' });
    await p.act(p.all('overview.mine')[0]!);
    expect(p.calls.kept.at(-1)).toEqual({ ...NOTHING, coachUserId: 'lukas' });
    // The epoch is never kept.
    const kept = p.calls.kept.length;
    await p.act(p.all('overview.epoch')[0]!, 'e3');
    expect(p.calls.reads.at(-1)).toEqual(['e3', { ...NOTHING, coachUserId: 'lukas' }]);
    expect(p.calls.kept).toHaveLength(kept);
    p.refuse(true);
    await p.act(p.all('overview.coach')[0]!, 'ruth');
    expect(p.all('overview.notKept')).toHaveLength(1);
    expect(p.all('overview.failed')).toHaveLength(1);
  });

  it('keeps what applies when a part of the choice fits nobody, so it does not come back later', async () => {
    const p = await render();
    await p.act(p.all('lists.filter.level')[0]!, 'o');
    await p.act(p.all('lists.filter.site')[0]!, 's1');
    await p.settle();
    expect(p.calls.kept.slice(-2)).toMatchObject([
      { siteId: 's1', levelId: 'o' },
      { siteId: 's1', levelId: '' },
    ]);
  });

  it('reads only the children whose plan or offering changed, and the whole page when one is gone', async () => {
    const p = await render();
    const mine = { ...NOTHING, coachUserId: 'lukas' };
    // Neither of a child who is not here, nor of one without a week, nor of an offering nobody here holds.
    for (const id of ['tim', 'leo']) p.live.plans.next(id);
    p.live.offerings.next('robotik');
    await p.settle();
    expect(p.calls.reads).toHaveLength(1);
    p.live.plans.next('nora');
    await p.settle();
    p.live.offerings.next('z');
    await p.settle();
    expect(p.calls.reads.slice(1)).toEqual([
      ['e2', mine, ['nora']],
      ['e2', mine, ['nora']],
    ]);
    expect(p.text('overview.child.open')).toEqual(['Nora K.', 'Leo K.']);
    p.leaves();
    p.live.plans.next('nora');
    await p.settle();
    expect(p.calls.reads.at(-1)).toEqual(['', undefined]);
    expect(p.text('overview.child.open')).toEqual(['Leo K.']);
  });

  it('prints the children who are ticked', async () => {
    const p = await render();
    expect(p.text('overview.pdf')).toEqual(['Alle Epochenpläne als PDF']);
    await p.act(p.all('overview.child.tick')[1]!);
    expect(p.text('overview.pdf')).toEqual(['Epochenpläne als PDF (1 von 2)']);
    await p.act(p.all('overview.pdf')[0]!);
    expect(p.calls.pdfs).toEqual([['e2', ['nora']]]);
    expect(p.all('overview.pdf.failed')).toHaveLength(1);
    await p.act(p.all('overview.toggleAll')[0]!);
    expect(p.all('overview.pdf')).toHaveLength(0);
    await p.act(p.all('overview.toggleAll')[0]!);
    expect(p.text('overview.pdf')).toEqual(['Alle Epochenpläne als PDF']);
    await p.act(p.all('overview.child.tick')[0]!);
    await p.act(p.all('overview.child.tick')[0]!);
    expect(p.text('overview.pdf')).toEqual(['Alle Epochenpläne als PDF']);
  });

  it('ticks and unticks only whom the search shows', async () => {
    const p = await render();
    const search = async (text: string) => {
      const field = p.all('search')[0] as HTMLInputElement;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await p.settle();
    };
    await p.act(p.all('overview.child.tick')[1]!); // Leo is not to be in the file
    await search('nora');
    await p.act(p.all('overview.toggleAll')[0]!);
    await p.act(p.all('overview.toggleAll')[0]!);
    await search('');
    expect(p.text('overview.pdf')).toEqual(['Epochenpläne als PDF (1 von 2)']);
  });

  it('has the planner behind a child for the secretary, and says so when there is nobody', async () => {
    const office = await render({ role: Role.ROLE_SECRETARY, own: '' });
    expect(office.all('overview.mine')).toHaveLength(0);
    expect(office.all('overview.nav.plans')).toHaveLength(0);
    expect(office.all('overview.child.open')[0]!.getAttribute('href')).toBe('/plan?student=nora&epoch=e2');
    TestBed.resetTestingModule();
    const nobody = await render({ readable: 0, own: '' });
    expect(nobody.text('overview.none')[0]).toContain('für kein Kind Coach');
  });
});

describe('the calls of the overview', () => {
  it('puts the pieces together', async () => {
    const request = vi.fn((_s: unknown, method: { name: string }) => {
      if (method.name === 'GetPlanOverview')
        return of({ head: PlanOverviewHead.fromPartial({ readable: 2 }), children: [nora] }, { children: [leo] });
      if (method.name === 'ExportWeekPlans')
        return of(
          { file: { fileName: 'a.pdf', data: new Uint8Array([1, 2]) } },
          { file: { fileName: 'a.pdf', data: new Uint8Array([3]) } },
        );
      return of({});
    });
    TestBed.configureTestingModule({
      providers: [PlanOverviewApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    const api = TestBed.inject(PlanOverviewApi);
    const got = await api.read('', undefined);
    expect([got.head.readable, got.children.map((c) => c.name)]).toEqual([2, ['Nora K.', 'Leo K.']]);
    const file = await api.pdf('e2', ['nora']);
    expect([file.fileName, [...file.data]]).toEqual(['a.pdf', [1, 2, 3]]);
    await api.keep(NOTHING);
    expect(request.mock.calls.at(-1)![1].name).toBe('SavePlanOverviewChoice');
  });
});

describe('the setting of the levels with the overview', () => {
  it('saves a level at once and goes back when it was not saved', async () => {
    let enabled = false;
    const request = vi.fn((_s: unknown, method: { name: string }, req: { enabled?: boolean }) => {
      if (method.name === 'SavePlanOverviewLevel') enabled = !!req.enabled;
      return of({ levels: [{ levelId: 'm', name: 'Mittelstufe', enabled }] });
    });
    TestBed.configureTestingModule({
      imports: [PlanOverviewSetting],
      providers: [
        { provide: I18n, useValue: { t: (k: string) => k } },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
      ],
    });
    const fixture = TestBed.createComponent(PlanOverviewSetting);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const box = () => el.querySelector<HTMLInputElement>('[data-e2e="planOverview.level"]')!;
    box().click();
    await fixture.whenStable();
    expect([box().checked, enabled]).toEqual([true, true]);
    expect(el.querySelector('[data-e2e="planOverview.status"]')!.textContent).toContain('saved');
    request.mockImplementationOnce(() => throwError(() => new Error('offline')));
    box().click();
    await fixture.whenStable();
    expect(box().checked).toBe(true);
    expect(el.querySelector('[data-e2e="planOverview.failed"]')).not.toBeNull();
  });
});
