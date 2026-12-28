import { Component, Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { BehaviorSubject } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  FamilyYearReport,
  GetFinishedYearReportResponse,
  PreviewYearReportResponse,
  YearReport,
  YearReportEndGap,
  YearReportGap,
  YearReportOverview,
  YearReportPrint,
  YearReportPrintState,
  YearReportRow,
} from '../../../gen/schulkern/learning/v1/year_report';
import { YearReportTemplate } from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { DocumentsPage } from './documents.page';
import { FamilyReportPage } from './family-report.page';
import { FinishPanel } from './finish-panel';
import { FinishedReport } from './finished-report';
import { Held } from './held';
import { LearningApi } from './learning.api';
import { OverviewTable } from './overview-table';
import { Withdrawal } from './withdrawal';
import { learningDictionary } from './learning.i18n';
import { Leaving } from './leave';
import { PrintCard } from './print-card';
import { TimelinePanel } from './timeline-panel';

// What becomes of a finished report (slice 6B.3; REQ-CUST-ACAD-075; UJ-02.S93, S94, S95, E87, E88, E97).

const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const params = new BehaviorSubject(convertToParamMap({ student: 'julia', year: 'y27' }));
const query = new BehaviorSubject(convertToParamMap({}));
let api: Record<string, unknown>;
let view: Role;
let mayLeave: () => boolean;

async function render(page: Type<unknown>) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: { paramMap: params, queryParamMap: query } },
      { provide: SessionStore, useValue: { view: () => view, me: () => ({ today: day(2027, 6, 30) }) } },
      { provide: Leaving, useValue: { mayLeave: () => Promise.resolve(mayLeave()) } },
      { provide: LearningApi, useValue: { changes: signal(0), reports: signal(0), connected: () => true, ...api } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('learning', learningDictionary);
  const fixture = TestBed.createComponent(page);
  const el: HTMLElement = fixture.nativeElement;
  document.body.append(el);
  const settle = async () => {
    for (let turn = 0; turn < 6; turn++) await fixture.whenStable();
  };
  await settle();
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  return {
    el,
    host: fixture.componentInstance,
    settle,
    all,
    text: (id: string) => all(id).map((x) => x.textContent!.replace(/\s+/g, ' ').trim()),
    click: async (id: string) => {
      all(id)[0]!.click();
      await settle();
    },
  };
}

beforeEach(() => {
  api = {};
  view = Role.ROLE_GUARDIAN;
  mayLeave = () => true;
  query.next(convertToParamMap({}));
});
afterEach(() => document.querySelectorAll('[ng-version]').forEach((e) => e.remove()));

const mine = (
  studentId: string,
  firstName: string,
  yearName: string,
  version = 1,
  more: Partial<FamilyYearReport> = {},
) =>
  FamilyYearReport.fromPartial({
    studentId,
    firstName,
    academicYearId: yearName,
    yearName,
    title: 'Jahresbericht',
    version: { version, finishedOn: day(2027, 6, 25) },
    ...more,
  });

const child = (id: string, name: string, infoOnly = false) => ({ id, name, infoOnly });

describe('the documents of a family', () => {
  it('shows one child at a time, the earlier version marked', async () => {
    api = {
      children: () => Promise.resolve([child('julia', 'Julia'), child('ben', 'Ben')]),
      mine: () =>
        Promise.resolve({
          reports: [
            mine('julia', 'Julia', '2026/27', 2, { fresh: true }),
            mine('julia', 'Julia', '2026/27', 1, { earlier: true }),
            mine('ben', 'Ben', '2026/27'),
          ],
        }),
    };
    const page = await render(DocumentsPage);
    expect(page.text('docs.child.choose')).toEqual(['Julia', 'Ben']);
    expect(page.text('docs.row.meta')).toEqual(['Version 2, berichtigt am 25.06.2027', 'Fertig am 25.06.2027']);
    expect(page.text('docs.row.earlier')).toEqual(['Frühere Version']);
    query.next(convertToParamMap({ student: 'ben' }));
    await page.settle();
    expect(page.text('docs.child')).toEqual(['Ben']);
    expect(page.all('docs.row')).toHaveLength(1);
  });

  it('shows nothing of one child for another who has no report yet', async () => {
    api = {
      children: () => Promise.resolve([child('nora', 'Nora'), child('leo', 'Leo'), child('mia', 'Mia', true)]),
      mine: () => Promise.resolve({ reports: [mine('nora', 'Nora', '2026/27')] }),
    };
    query.next(convertToParamMap({ student: 'leo' }));
    const page = await render(DocumentsPage);
    expect(page.text('docs.child')).toEqual(['Leo']);
    expect(page.all('docs.row')).toEqual([]);
    expect(page.text('docs.none')).toEqual([
      'Noch leer.Sobald ein Bericht für dich bereit ist, liegt er hier und du bekommst eine Mitteilung.',
    ]);
    // Whoever is entered for information only gets no notice, so none is promised.
    query.next(convertToParamMap({ student: 'mia' }));
    await page.settle();
    expect(page.text('docs.none')).toEqual(['Noch leer.Sobald ein Bericht bereit ist, liegt er hier.']);
    // A child she has no link to any more is not the first of the others.
    query.next(convertToParamMap({ student: 'somebody' }));
    await page.settle();
    expect(page.all('docs.row')).toEqual([]);
  });

  it('shows a student her own without choosing a child', async () => {
    view = Role.ROLE_STUDENT_OS;
    api = { mine: () => Promise.resolve({ reports: [mine('emma', 'Emma', '2026/27')] }) };
    const page = await render(DocumentsPage);
    expect(page.all('docs.row')).toHaveLength(1);
    expect(page.all('docs.child.choose')).toEqual([]);
  });
});

describe('a finished report', () => {
  const answer = (report: FamilyYearReport, others: FamilyYearReport[]) =>
    GetFinishedYearReportResponse.fromPartial({
      title: 'Jahresbericht Julia Widmer',
      yearName: report.yearName,
      yearLine: `Schuljahr ${report.yearName}`,
      schoolName: 'Spiel-Schule',
      language: 'fr-CH',
      sections: [{ title: 'Apprendre', paragraphs: [{ heading: '', text: 'Julia a aidé les autres.' }] }],
      report,
      others,
    });

  it('names the other school years, and says when it is an earlier one', async () => {
    const [now, before] = [mine('julia', 'Julia', '2026/27'), mine('julia', 'Julia', '2025/26')];
    api = {
      finished: (_: string, year: string) =>
        Promise.resolve(year === 'y27' ? answer(now, [before]) : answer(before, [now])),
    };
    const page = await render(FamilyReportPage);
    expect(page.el.querySelector('article')!.lang).toBe('fr-CH');
    expect(page.all('yf.past')).toEqual([]);
    expect(page.text('yf.years')[0]).toContain('Jahresbericht 2025/26');
    params.next(convertToParamMap({ student: 'julia', year: 'y26' }));
    await page.settle();
    expect(page.text('yf.past')).toEqual(['Das ist ein Bericht aus einem früheren Schuljahr.']);
    params.next(convertToParamMap({ student: 'julia', year: 'y27' }));
  });

  it('leaves nothing on the screen once the link to the child has ended', async () => {
    const reports = signal(0);
    let open = true;
    api = {
      reports,
      finished: () =>
        open
          ? Promise.resolve(answer(mine('julia', 'Julia', '2026/27', 1, { infoOnly: true }), []))
          : Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'year_report')),
    };
    const page = await render(FamilyReportPage);
    expect(page.text('yf.infoOnly')[0]).toContain('Du bist für Julia als «nur Information» eingetragen.');
    open = false;
    reports.set(1);
    await page.settle();
    expect(page.all('yf.title')).toEqual([]);
    expect(page.text('yf.failed')).toEqual(['Dieser Bericht ist für dich nicht offen.']);
  });
});

describe('finishing a report', () => {
  const report = (version: bigint) =>
    YearReport.fromPartial({
      studentId: 'julia',
      academicYearId: 'y27',
      firstName: 'Julia',
      lastName: 'Widmer',
      title: 'Jahresbericht',
      canFinish: true,
      sections: [
        {
          fields: [
            {
              key: { blockId: 'b' },
              name: 'Schlusssatz',
              rowVersion: version,
              updatedByName: 'Petra Lang',
              updatedAt: new Date('2027-06-25T12:06:00Z'),
            },
          ],
        },
      ],
    });

  @Component({
    imports: [FinishPanel],
    template: `@if (held.value(); as r) {
      <sk-yr-finish [held]="held" [report]="r" (finishing)="finishing.push($event)" />
    }`,
  })
  class Host {
    readonly held = new Held<YearReport>(() => Promise.resolve(server.report));
    readonly finishing: boolean[] = [];
    constructor() {
      void this.held.reload();
    }
  }
  let server: {
    report: YearReport;
    sum: string;
    gaps: Partial<YearReportGap>[];
    readers: string[];
    noSignature?: boolean;
    withdrawsEarlier?: boolean;
  };
  let finished: { contentSha256: string; overrideReason: string }[];
  let refuse: Error | undefined;
  let shut: Error | undefined;

  beforeEach(() => {
    shut = undefined;
    server = { report: report(1n), sum: 'one', gaps: [], readers: ['Nicole Kaufmann', 'Peter Kaufmann'] };
    finished = [];
    refuse = undefined;
    api = {
      preview: () => {
        if (shut) return Promise.reject(shut);
        return Promise.resolve(
          PreviewYearReportResponse.fromPartial({
            pdf: new Uint8Array([1]),
            contentSha256: server.sum,
            gaps: server.gaps,
            readers: server.readers,
            noSignature: server.noSignature,
            withdrawsEarlier: server.withdrawsEarlier,
            visibleFrom: day(2027, 6, 30),
          }),
        );
      },
      finish: (r: (typeof finished)[number]) => (refuse ? Promise.reject(refuse) : Promise.resolve(finished.push(r))),
    };
  });

  it('names what is missing at the end, and that somebody signs by hand', async () => {
    server.gaps = [
      { end: YearReportEndGap.YEAR_REPORT_END_GAP_DATE },
      { end: YearReportEndGap.YEAR_REPORT_END_GAP_LEADERSHIP },
      { name: 'Ziele', responsible: ['Daniel Ryser'] },
    ];
    server.noSignature = true;
    refuse = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'unreadable:Karin Tobler');
    const page = await render(Host);
    await page.click('yr.finish.open');
    expect(page.text('yr.finish.gaps')).toEqual([
      'Datum am Schluss: Es fehlt im Fahrplan der Vorlage.' +
        'Unterschrift: Für diesen Standort ist niemand der Schulleitung bestimmt (Einstellungen der Briefe).' +
        'Leer: Ziele (Daniel Ryser)',
    ]);
    expect(page.text('yr.finish.noSignature')[0]).toContain('bleibt Platz für die Unterschrift von Hand');
    const reason = page.all('yr.finish.reason')[0] as HTMLTextAreaElement;
    reason.value = 'Eilt.';
    reason.dispatchEvent(new Event('input'));
    await page.click('yr.finish.go');
    expect(page.text('yr.finish.error')[0]).toContain('Das Bild der Unterschrift von Karin Tobler');
  });

  it('says whose signature does not open when already the preview is refused, and what to do', async () => {
    shut = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'unreadable:Karin Tobler');
    const page = await render(Host);
    for (const button of ['yr.finish.open', 'yr.finish.preview']) {
      await page.click(button);
      expect(page.text('yr.finish.error')[0]).toContain(
        'Das Bild der Unterschrift von Karin Tobler lässt sich nicht öffnen. Karin Tobler wählt es im eigenen Konto',
      );
      expect(page.all('yr.finish.ask')).toEqual([]);
    }
    shut = new Error('offline');
    await page.click('yr.finish.open');
    expect(page.text('yr.finish.error')[0]).not.toContain('Unterschrift');
  });

  it('says what becomes of the earlier version, and finishes what it said', async () => {
    server.withdrawsEarlier = true;
    const page = await render(Host);
    await page.click('yr.finish.open');
    expect(page.text('yr.finish.withdraws')).toEqual([
      'Die frühere Version wird sofort zurückgezogen, die neue liest die Familie erst ab 30.06.2027. Bis dahin liest sie keine.',
    ]);
    await page.click('yr.finish.go');
    expect(finished).toMatchObject([{ withdrawsEarlier: true }]);
  });

  it('asks only once a choice still on its way is saved, so the question names it', async () => {
    const page = await render(Host);
    let saved!: () => void;
    const held = (page.host as Host).held;
    void held.act(() => new Promise<void>((resolve) => (saved = resolve)));
    await page.click('yr.finish.open');
    expect(page.all('yr.finish.go')).toEqual([]);
    server.withdrawsEarlier = true;
    saved();
    await vi.waitFor(() => expect(page.text('yr.finish.withdraws')).toHaveLength(1));
  });

  it('says who changed what since the preview, and asks for it again', async () => {
    const page = await render(Host);
    await page.click('yr.finish.preview');
    server.report = report(2n);
    server.sum = 'two';
    await page.click('yr.finish.open');
    expect(page.text('yr.finish.stale')[0]).toContain('Petra Lang hat «Schlusssatz» um 14:06 geändert.');
    await page.click('yr.finish.again');
    await page.click('yr.finish.open');
    expect(page.text('yr.finish.readers')).toEqual([
      'Nicole Kaufmann und Peter Kaufmann lesen ihn ab 30.06.2027 und werden dann informiert.',
    ]);
    await page.click('yr.finish.go');
    expect(finished).toEqual([
      {
        studentId: 'julia',
        academicYearId: 'y27',
        contentSha256: 'two',
        visibleFrom: day(2027, 6, 30),
        overrideReason: '',
        withdrawsEarlier: false,
      },
    ]);
  });

  it('does the same when the change comes while the question stands there, and finishes nothing without a connection', async () => {
    const page = await render(Host);
    server.readers = [];
    await page.click('yr.finish.open');
    expect(page.text('yr.finish.readers')[0]).toContain('Gib den Bericht gedruckt ab.');
    refuse = new Error('offline');
    await page.click('yr.finish.go');
    expect(page.text('yr.finish.error')).toEqual(['Nicht gespeichert. Bitte noch einmal versuchen.']);
    refuse = new GrpcError(GrpcStatus.ABORTED, 'stale');
    await page.click('yr.finish.go');
    expect(page.text('yr.finish.stale')[0]).toContain('Nicht fertiggestellt.');
    expect(finished).toEqual([]);
  });

  it('names who changed which field also when she never asked for the preview', async () => {
    const page = await render(Host);
    await page.click('yr.finish.open');
    server.report = report(2n);
    refuse = new GrpcError(GrpcStatus.ABORTED, 'stale');
    await page.click('yr.finish.go');
    expect(page.text('yr.finish.stale')[0]).toContain('Petra Lang hat «Schlusssatz» um 14:06 geändert.');
  });

  it('finishes nothing while her words wait, and keeps the reason she typed', async () => {
    server.gaps = [{ name: 'Einstiegssatz', responsible: [] }];
    const page = await render(Host);
    const reason = () => page.all('yr.finish.reason')[0] as HTMLTextAreaElement;
    await page.click('yr.finish.open');
    reason().value = 'War lange krank.';
    reason().dispatchEvent(new Event('input'));
    mayLeave = () => false;
    await page.click('yr.finish.go');
    expect(finished).toEqual([]);
    expect(page.all('yr.finish.ask')).toHaveLength(1);
    mayLeave = () => true;
    await page.click('yr.finish.cancel');
    await page.click('yr.finish.open');
    expect(reason().value).toBe('War lange krank.');
    refuse = new GrpcError(GrpcStatus.ABORTED, 'stale');
    await page.click('yr.finish.go');
    refuse = undefined;
    await page.click('yr.finish.again');
    expect(document.activeElement).toBe(page.all('yr.finish.open')[0]);
    await page.click('yr.finish.open');
    await page.click('yr.finish.go');
    expect(finished).toMatchObject([{ overrideReason: 'War lange krank.' }]);
  });
});

describe('a finished report for the staff', () => {
  const version = (more: object) => ({ version: 2, familyVersion: 1, finishedOn: day(2027, 6, 25), ...more });

  // Version 2 was taken back before its day: what the family reads follows from every version, not from the last one.
  it.each([
    [0, 'nie, sie wurde vorher berichtigt'],
    [1, 'liest Version 1'],
  ])('says what the family reads of a version that was taken back (%i)', async (familyReads, text) => {
    view = Role.ROLE_SECRETARY;
    const report = YearReport.fromPartial({ studentId: 'julia', version: version({}), correcting: true, familyReads });
    @Component({
      imports: [FinishedReport],
      template: `<sk-yr-finished [held]="held" [report]="report" [onCorrected]="nothing" />`,
    })
    class Host {
      readonly held = new Held<YearReport>(() => Promise.resolve(report));
      readonly report = report;
      readonly nothing = () => undefined;
    }
    const page = await render(Host);
    expect(page.text('yr.finished.family')).toEqual([text]);
    expect(page.all('yr.finished.pdf')).toEqual([]);
    expect(page.all('yr.end')).toEqual([]);
    expect(page.all('yr.finished.notes')).toEqual([]);
  });

  it('ends with the date, the line, the picture or room for it, and the name, and shows the notes of the reading', async () => {
    const end = { dateLine: 'Spielhausen, Juli 2027', line: 'für das Team', name: 'Karin Tobler' };
    let report = YearReport.fromPartial({
      studentId: 'julia',
      version: version({}),
      end: { ...end, signature: new Uint8Array([255, 216]) },
      reading: { notes: [{ noteId: 'n', byName: 'Lukas Meier', sectionTitle: 'Lernen', text: 'Schön.', done: true }] },
    });
    @Component({
      imports: [FinishedReport],
      template: `<sk-yr-finished [held]="held" [report]="report" [onCorrected]="nothing" />`,
    })
    class Host {
      readonly held = new Held<YearReport>(() => Promise.resolve(report));
      readonly report = report;
      readonly nothing = () => undefined;
    }
    const page = await render(Host);
    expect(page.text('yr.end')).toEqual(['Spielhausen, Juli 2027für das TeamKarin Tobler']);
    expect(page.all('yr.end.signature')[0]!.getAttribute('alt')).toBe('Unterschrift von Karin Tobler');
    expect(page.text('yr.finished.note')).toEqual(['Bemerkung von Lukas Meier · Lernen Schön. Erledigt']);
    TestBed.resetTestingModule();
    report = YearReport.fromPartial({ studentId: 'julia', version: version({}), end: { ...end, unreadable: true } });
    const without = await render(Host);
    expect([without.all('yr.end.signature').length, without.all('yr.end.room').length]).toEqual([0, 1]);
    expect(without.text('yr.end')[0]).toContain('lässt sich gerade nicht öffnen');
  });
});

describe('withdrawing the earlier version', () => {
  it('is chosen while the report is corrected, and stays as it was when it is not saved', async () => {
    let report = YearReport.fromPartial({ studentId: 'julia', academicYearId: 'y27', familyReads: 1 });
    const chosen: boolean[] = [];
    let refuse = false;
    api = {
      withdraw: (_student: string, _year: string, withdraws: boolean) => {
        if (refuse) return Promise.reject(new Error('offline'));
        chosen.push(withdraws);
        report = { ...report, withdrawsEarlier: withdraws };
        return Promise.resolve();
      },
    };
    @Component({
      imports: [Withdrawal],
      template: `<sk-yr-withdrawal [held]="held" [report]="held.value() ?? first" />`,
    })
    class Host {
      readonly held = new Held<YearReport>(() => Promise.resolve(report));
      readonly first = report;
      constructor() {
        void this.held.reload();
      }
    }
    const page = await render(Host);
    const box = () => page.all('yr.withdraw')[0] as HTMLInputElement;
    await page.click('yr.withdraw');
    expect(box().checked).toBe(true);
    refuse = true;
    await page.click('yr.withdraw');
    expect(box().checked).toBe(true);
    expect(page.text('yr.withdraw.failed')).toEqual(['Nicht gespeichert. Bitte noch einmal versuchen.']);
    refuse = false;
    await page.click('yr.withdraw');
    expect(chosen).toEqual([true, false]);
    expect(page.all('yr.withdraw.failed')).toEqual([]);
  });

  it('shows the last choice while the ones before are saved, and saves it', async () => {
    let report = YearReport.fromPartial({ studentId: 'julia', academicYearId: 'y27', withdrawsEarlier: false });
    const open: { withdraws: boolean; answer: (ok: boolean) => void }[] = [];
    api = {
      withdraw: (_s: string, _y: string, withdraws: boolean) =>
        new Promise<void>((resolve, reject) => {
          const answer = (ok: boolean) => {
            if (!ok) return reject(new Error('lost'));
            report = YearReport.fromPartial({ ...report, withdrawsEarlier: withdraws });
            resolve();
          };
          open.push({ withdraws, answer });
        }),
    };
    @Component({
      imports: [Withdrawal],
      template: `<sk-yr-withdrawal [held]="held" [report]="held.value() ?? first" />`,
    })
    class Host {
      readonly held = new Held<YearReport>(() => Promise.resolve(report));
      readonly first = report;
      constructor() {
        void this.held.reload();
      }
    }
    const page = await render(Host);
    const box = () => page.all('yr.withdraw')[0] as HTMLInputElement;
    const answer = async (nth: number, ok = true) => {
      open[nth]!.answer(ok);
      await page.settle();
    };
    await page.click('yr.withdraw');
    await page.click('yr.withdraw');
    expect(box().checked).toBe(false);
    // The answer to the first choice comes after the second one was made.
    await answer(0);
    expect(box().checked).toBe(false);
    await page.click('yr.withdraw');
    expect(box().checked).toBe(true);
    await answer(1);
    expect(box().checked).toBe(true);
    await answer(2);
    expect(open.map((o) => o.withdraws)).toEqual([true, false, true]);
    expect([box().checked, report.withdrawsEarlier]).toEqual([true, true]);

    // Off, on, off, and the last one is lost: the box shows what the school holds.
    for (let i = 0; i < 3; i++) await page.click('yr.withdraw');
    await answer(3);
    await answer(4);
    expect(box().checked).toBe(false);
    await answer(5, false);
    expect([box().checked, report.withdrawsEarlier]).toEqual([true, true]);
    expect(page.all('yr.withdraw.failed')).toHaveLength(1);
  });

  it('leaves the version with who and when, and a PDF for the leadership alone', async () => {
    const withdrawn = (version: number, more: object) => ({
      version,
      withdrawnAt: new Date('2027-07-01T12:06:00Z'),
      ...more,
    });
    const asked: number[] = [];
    api = {
      reportFile: (_s: string, _y: string, version: number) => {
        asked.push(version);
        return Promise.reject(new Error('offline'));
      },
    };
    const report = YearReport.fromPartial({
      studentId: 'julia',
      version: { version: 3, familyVersion: 3, finishedOn: day(2027, 7, 1) },
      withdrawn: [withdrawn(2, { withdrawnByName: 'Daniel Ryser', opens: true }), withdrawn(1, {})],
    });
    @Component({
      imports: [FinishedReport],
      template: `<sk-yr-finished [held]="held" [report]="report" [onCorrected]="nothing" />`,
    })
    class Host {
      readonly held = new Held<YearReport>(() => Promise.resolve(report));
      readonly report = report;
      readonly nothing = () => undefined;
    }
    const page = await render(Host);
    expect(page.text('yr.withdrawn.version')).toEqual([
      'Version 2 · zurückgezogen von Daniel Ryser am 01.07.2027, 14:06 PDF der Version 2',
      'Version 1 · zurückgezogen am 01.07.2027, 14:06',
    ]);
    await page.click('yr.withdrawn.pdf');
    await page.click('yr.finished.pdf');
    expect(asked).toEqual([2, 3]);
  });
});

describe('the enclosure', () => {
  it('shows the figures, the epochs and the subjects before the table when the whole evaluation is enclosed', async () => {
    const overview = YearReportOverview.fromPartial({
      note: 'In WS.',
      columns: ['Modul', 'Fach', 'abgeschl.', 'Upgrade', 'besucht', 'nicht abgeschl.'],
      epochs: [
        { name: 'Epoche 1', rows: [{ module: 'Algebra', cells: ['4', '', '', ''] }], sums: ['4', '0', '0', '0'] },
      ],
      explanation: { title: 'Erklärungen', blocks: [{ runs: [{ text: 'Text.' }] }] },
      evaluation: {
        figures: [
          { label: 'Eingeschrieben', value: '24 WS', text: '12 Module' },
          { label: 'Module', value: '3' },
        ],
        epochsTitle: 'Epochen',
        epochs: [{ name: 'Epoche 1', first: '19 von 24 WS', length: 1000, done: 800 }, { name: 'Epoche 2' }],
        subjectsTitle: 'Nach Fach',
        subjects: [{ name: 'Mathematik', value: '4 von 5', track: 500, fill: 800 }],
        modulesTitle: 'Alle Module',
      },
    });
    @Component({ imports: [OverviewTable], template: `<sk-yr-overview [overview]="overview" language="de-CH" />` })
    class Host {
      readonly overview = overview;
    }
    const page = await render(Host);
    expect(page.text('yr.overview.figures')[0]).toContain('24 WS · 12 Module');
    expect(page.all('yr.overview.epochs')[0]!.querySelectorAll('.sk-bar')).toHaveLength(1);
    expect(page.text('yr.overview.subjects')[0]).toContain('Mathematik');
    expect(page.text('box')).toEqual(['ErklärungenText.']);
    overview.evaluation = undefined;
    TestBed.resetTestingModule();
    const without = await render(Host);
    expect(without.all('yr.overview.figures')).toEqual([]);
    expect(without.all('yr.overview.epoch')).toHaveLength(1);
  });
});

describe('printing', () => {
  const rows = signal<YearReportRow[]>([]);
  const print = signal<YearReportPrint | undefined>(undefined);

  const readAgain = vi.fn();

  @Component({
    imports: [PrintCard],
    template: `<sk-yr-print [rows]="rows()" [print]="print()" [choice]="choice" (asked)="readAgain()" />`,
  })
  class Host {
    readonly rows = rows;
    readonly print = print;
    readonly choice = { academicYearId: 'y27', siteId: 'lernwil', classId: '', templateId: '' };
    readonly readAgain = readAgain;
  }
  const made = (state: YearReportPrintState) =>
    YearReportPrint.fromPartial({
      printId: 'p',
      state,
      label: '2026/27 · Seedorf',
      siteId: 'seedorf',
      classId: 'c',
      templateId: 't',
    });
  const row = (name: string, finished: boolean) => YearReportRow.fromPartial({ studentId: name, name, finished });

  it('reads the list again when the PDF is refused, because it may be out of date by now', async () => {
    api = { printFile: () => Promise.reject(new Error('outdated')) };
    rows.set([row('Julia', true)]);
    print.set(made(YearReportPrintState.YEAR_REPORT_PRINT_STATE_READY));
    const page = await render(Host);
    readAgain.mockClear();
    await page.click('yr.print.open');
    expect(readAgain).toHaveBeenCalledOnce();
  });

  it('names whose reports are not finished: up to three, else two and how many more', async () => {
    rows.set([row('Julia', true), row('Marco', false), row('Laura', false), row('Simon', false)]);
    print.set(undefined);
    const page = await render(Host);
    const is = (text: string) => expect(page.text('yr.print.count')).toEqual([text]);
    is('1 fertiger Bericht. Noch nicht fertig: Marco, Laura und Simon.');
    rows.update((all) => [...all, row('Chloé', false)]);
    await page.settle();
    is('1 fertiger Bericht. Noch nicht fertig: Marco, Laura und 2 weitere.');
    rows.set([row('Julia', true), row('Emma', true)]);
    await page.settle();
    is('2 fertige Berichte.');
    rows.set([row('Marco', false)]);
    await page.settle();
    is('Noch kein fertiger Bericht. Noch nicht fertig: Marco.');
    expect(page.all('yr.print.all')).toEqual([]);
  });

  it('says what was printed, and tries the same again whatever the list shows by now', async () => {
    const asked: object[] = [];
    api = { requestPrint: (r: object) => Promise.resolve(asked.push(r)) };
    rows.set([row('Julia', true)]);
    print.set(made(YearReportPrintState.YEAR_REPORT_PRINT_STATE_FAILED));
    const page = await render(Host);
    expect(page.text('yr.print.failed')[0]).toContain('Das PDF konnte nicht erstellt werden.2026/27 · Seedorf');
    await page.click('yr.print.again');
    expect(asked).toEqual([{ academicYearId: 'y27', siteId: 'seedorf', classId: 'c', templateId: 't' }]);
    await page.click('yr.print.all');
    expect(asked[1]).toEqual({ academicYearId: 'y27', siteId: 'lernwil', classId: '', templateId: '' });
    // What is not in it is named, all of them.
    const leftOut = ['Levin Kaufmann', 'Emma Vogel', 'Julia Widmer', 'Marco Bieri'];
    for (const state of [
      YearReportPrintState.YEAR_REPORT_PRINT_STATE_READY,
      YearReportPrintState.YEAR_REPORT_PRINT_STATE_FAILED,
    ]) {
      print.set({ ...made(state), leftOut });
      await page.settle();
      expect(page.text('yr.print.leftOut')).toEqual([
        'Nicht dabei, weil sich das Bild der Unterschrift nicht öffnen lässt: Levin Kaufmann, Emma Vogel, Julia Widmer und Marco Bieri.',
      ]);
    }
    // One that holds a withdrawn version is not opened any more, but made anew with the same filter.
    print.set({ ...made(YearReportPrintState.YEAR_REPORT_PRINT_STATE_READY), outdated: true });
    await page.settle();
    expect(page.all('yr.print.open')).toEqual([]);
    expect(page.text('yr.print.outdated')[0]).toContain('nicht mehr aktuell');
    await page.click('yr.print.renew');
    expect(asked[2]).toEqual(asked[0]);
    print.set(made(YearReportPrintState.YEAR_REPORT_PRINT_STATE_QUEUED));
    await page.settle();
    expect(page.text('yr.print.making')).toEqual(['2026/27 · SeedorfDas PDF wird erstellt. Du kannst weiterarbeiten.']);
    expect(page.all('yr.print.all')).toEqual([]);
  });
});

describe('the day the families read from', () => {
  const template = signal(YearReportTemplate.fromPartial({ templateId: 't', visibleFrom: day(2027, 7, 5) }));
  let saved: unknown[];
  let waiting: { reports: number; families: number };

  @Component({
    imports: [TimelinePanel],
    template: `<sk-yr-timeline [held]="held" [template]="template()" />`,
  })
  class Host {
    readonly template = template;
    readonly held = new Held<YearReportTemplate>(() => Promise.resolve(template()));
    constructor() {
      void this.held.reload();
    }
  }

  beforeEach(() => {
    saved = [];
    waiting = { reports: 3, families: 2 };
    // The server decides what day it is; here it is 2027-06-30.
    api = {
      saveTemplate: (r: { visibleFrom: { day?: ReturnType<typeof day> }; tellFamilies: boolean }) => {
        const d = r.visibleFrom.day;
        const now = !d || d.month < 7;
        if (now && !r.tellFamilies && waiting.reports > 0)
          return Promise.reject(
            new GrpcError(GrpcStatus.FAILED_PRECONDITION, `tells:${waiting.reports}:${waiting.families}`),
          );
        return Promise.resolve(saved.push(d ?? 'none'));
      },
    };
  });

  it('asks before it tells families at once: a day that has come, today, or none', async () => {
    const page = await render(Host);
    const field = page.all('yr.timeline.visible')[0] as HTMLInputElement;
    const type = async (text: string) => {
      field.value = text;
      field.dispatchEvent(new Event('input'));
      field.dispatchEvent(new Event('change'));
      await page.settle();
    };
    for (const text of ['30.06.2027', '01.06.2027', '']) {
      await type(text);
      expect(page.text('yr.timeline.ask')[0]).toContain(
        'Fertig und noch nicht sichtbar: 3 Berichte. Mit diesem Tag werden 2 Familien jetzt informiert und lesen sofort.',
      );
      expect(document.activeElement).toBe(page.all('yr.timeline.ask.title')[0]);
      await page.click('yr.timeline.ask.cancel');
      expect(field.value).toBe('05.07.2027');
    }
    expect(saved).toEqual([]);
    // A day ahead tells nobody, and neither does one without a finished report.
    await type('01.07.2027');
    waiting = { reports: 0, families: 0 };
    await type('29.06.2027');
    expect(saved).toEqual([day(2027, 7, 1), day(2027, 6, 29)]);
    waiting = { reports: 1, families: 1 };
    await type('');
    expect(page.text('yr.timeline.ask')[0]).toContain('1 Bericht. Mit diesem Tag wird 1 Familie jetzt informiert');
    await page.click('yr.timeline.ask.go');
    expect(saved.at(-1)).toBe('none');
    expect(page.all('yr.timeline.ask')).toEqual([]);
  });
});
