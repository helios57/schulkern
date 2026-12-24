import { describe, expect, it } from 'vitest';
import { CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import {
  EpochReport,
  ReportFigures,
  ReportModule,
  ReportState,
  SubjectFigures,
  SubjectGroup,
  TargetStanding,
  UncountedModule,
  UncountedReason,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { I18n } from '../../../core/i18n/i18n';
import texts from '../../../../i18n/de-CH/reports.json';
import { amount, band, epochTiles, lookOf, rowOf, subjectBars, uncountedOf, yearLabel } from './report';

/** The German texts, as the page has them. */
const i18n = {
  locale: () => 'de-CH',
  t: (key: string, params: Record<string, string | number> = {}) => {
    const text = (texts as Record<string, string>)[key.replace('reports.', '')] ?? key;
    return text.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name]));
  },
} as unknown as I18n;

/** Epoch 2 of Nora (UJ-02.S8). */
const figures = (p: Partial<ReportFigures> = {}): ReportFigures =>
  ReportFigures.fromPartial({
    modules: 14,
    completedModules: 13,
    notCompletedModules: 1,
    enrolledTenths: 205,
    completedTenths: 190,
    notCompletedTenths: 15,
    percent: 93,
    ...p,
  });

const report = (p: Partial<EpochReport> = {}): EpochReport => ({
  ...EpochReport.fromPartial({
    state: ReportState.REPORT_STATE_ENDED,
    target: {
      minTenths: 220,
      maxTenths: 240,
      standing: TargetStanding.TARGET_STANDING_UNDER,
      missingTenths: 30,
    },
    epoch: {
      number: 2,
      dates: {
        firstDay: { year: 2026, month: 10, day: 26 },
        closingFirstDay: { year: 2026, month: 12, day: 14 },
        closingLastDay: { year: 2026, month: 12, day: 18 },
      },
    },
  }),
  figures: figures(),
  ...p,
});

const words = (r: EpochReport, own = true) =>
  epochTiles(i18n, r, own).map((t) => `${t.key}: ${t.value} ${t.unit} (${t.text})`);

describe('the tiles of a report', () => {
  it('reads Epoch 2 of Nora: 20,5 and 19 WS, 13 of 14 modules, 3 WS below the target', () => {
    expect(words(report())).toEqual([
      'enrolled: 20,5 WS (14 Module)',
      'completed: 19 WS (1,5 WS nicht abgeschlossen)',
      'modules: 13 von 14 (abgeschlossen)',
      'target: 22–24 WS (3 WS unter deinem Ziel)',
    ]);
    expect(words(report(), false)[3]).toBe('target: 22–24 WS (3 WS unter dem Ziel)');
  });

  it('names what is open while the epoch runs, and judges no target yet', () => {
    const r = report({
      figures: figures({ completedModules: 12, openModules: 1, openTenths: 20, completedTenths: 170 }),
    });
    r.target!.standing = TargetStanding.TARGET_STANDING_OPEN;
    expect(words(r).slice(1)).toEqual([
      'completed: 17 WS (2 WS noch offen · 1,5 WS nicht abgeschlossen)',
      'modules: 12 von 14 (abgeschlossen · 1 offen)',
      'target: 22–24 WS (Wird nach dem Ende der Epoche berechnet.)',
    ]);
  });

  it('shows a planned epoch without completions', () => {
    const r = report({ state: ReportState.REPORT_STATE_PLANNED });
    r.target = { ...r.target!, standing: TargetStanding.TARGET_STANDING_REACHED, individual: true };
    expect(words(r).slice(1)).toEqual([
      'completed: –  (Epoche beginnt am 26.10.2026)',
      'modules: 14 geplant (Abschluss in der Woche 14.12.–18.12.2026)',
      'target: 22–24 WS (Eigene Vorgabe · Plan mit 20,5 WS)',
    ]);
  });

  it('counts modules when none has weekly hours, without a target', () => {
    const f = ReportFigures.fromPartial({
      modules: 5,
      completedModules: 4,
      notCompletedModules: 1,
      byModules: true,
      percent: 80,
    });
    expect(words(report({ figures: f, target: undefined }))).toEqual([
      'enrolled: 5 Module (ohne Wochenstunden)',
      'completed: 4 von 5 (1 nicht abgeschlossen)',
      'share: 80 %  (der Module abgeschlossen)',
    ]);
    expect(amount(i18n, f)).toBe('4 von 5 Modulen');
    expect(amount(i18n, figures())).toBe('19 von 20,5 WS');
  });
});

describe('the summary by subject', () => {
  const subject = (group: SubjectGroup, name: string, f: Partial<ReportFigures>): SubjectFigures => ({
    group,
    name,
    colour: name === 'Deutsch' ? 4 : 0,
    figures: ReportFigures.fromPartial(f),
  });
  const list = [
    subject(SubjectGroup.SUBJECT_GROUP_SUBJECT, 'Deutsch', { modules: 2, enrolledTenths: 30, completedTenths: 15 }),
    subject(SubjectGroup.SUBJECT_GROUP_NONE, '', {
      modules: 1,
      completedModules: 1,
      enrolledTenths: 10,
      completedTenths: 10,
    }),
    subject(SubjectGroup.SUBJECT_GROUP_SELF, '', { modules: 1, byModules: true }),
  ];

  it('scales every bar to the largest subject and names the two groups without a subject', () => {
    expect(subjectBars(i18n, list, false)).toEqual([
      { name: 'Deutsch', value: '1,5 von 3 WS', track: 100, fill: 50, colour: 4 },
      { name: 'ohne Fach', value: '1 von 1 WS', track: 33.3, fill: 100, colour: 0 },
      { name: 'Selbstmodule', value: '0 von 0 WS', track: 0, fill: 0, colour: 0 },
    ]);
    expect(subjectBars(i18n, list, false, true)[0]!.value).toBe('3 WS');
  });

  it('counts modules in a report without weekly hours', () => {
    expect(subjectBars(i18n, list, true).map((b) => b.value)).toEqual([
      '0 von 2 Modulen',
      '1 von 1 Modul',
      '0 von 1 Modul',
    ]);
  });
});

describe('the rows of a report', () => {
  it('writes a module with its percents, a self module and one without weekly hours', () => {
    const holz = ReportModule.fromPartial({
      enrolmentId: 'e1',
      title: 'Holzwerkstatt II',
      subjectName: 'Werken',
      kind: ModuleKind.MODULE_KIND_GUIDED,
      workloadTenths: 20,
      status: CompletionStatus.COMPLETION_STATUS_COMPLETED,
      testsPercent: 85,
      assignmentsPercent: 90,
    });
    expect(rowOf(i18n, holz, false)).toMatchObject({
      id: 'e1',
      ws: '2',
      wsLong: '2 WS',
      tests: '85 %',
      tasks: '90 %',
      comment: '–',
      subject: 'Werken',
      self: false,
    });
    const self = ReportModule.fromPartial({ selfModuleId: 's1', title: 'Solar-Wetterstation', workloadTenths: 15 });
    expect(rowOf(i18n, self, false)).toMatchObject({
      id: 's1',
      title: 'Selbstmodul «Solar-Wetterstation»',
      subject: 'Selbstmodul',
      wsLong: '1,5 WS',
      tests: '–',
      look: { key: 'reports.status.open' },
    });
    const offer = rowOf(i18n, ReportModule.fromPartial({ enrolmentId: 'e2', title: 'Kochen' }), false);
    expect([offer.ws, offer.wsLong, offer.subject]).toEqual(['–', 'ohne WS', 'ohne Fach']);
  });

  it('gives each status its word and tone, and a planned module none of them', () => {
    const look = (s: CompletionStatus) => `${lookOf(s).key} ${lookOf(s).tone}`;
    expect([0, 1, 2, 3, 4, 5, 6].map((s) => look(s as CompletionStatus))).toEqual([
      'reports.status.open neutral',
      'reports.status.done ok',
      'reports.status.not danger',
      'reports.status.upgrade ok',
      'reports.status.attended ok',
      'reports.status.missing warn',
      'reports.status.open neutral',
    ]);
    expect(lookOf(CompletionStatus.COMPLETION_STATUS_COMPLETED, true).key).toBe('reports.status.planned');
  });

  it('says why a module is not counted', () => {
    const gone = UncountedModule.fromPartial({
      title: 'Schulband',
      reason: UncountedReason.UNCOUNTED_REASON_WITHDRAWN,
      workloadTenths: 10,
      endedOn: { year: 2026, month: 11, day: 10 },
      approvedByName: 'Lukas Meier',
    });
    expect(uncountedOf(i18n, gone)).toMatchObject({
      chip: 'Abgebrochen · 1 WS',
      text: 'Am 10.11.2026 abgemeldet, angenommen von Lukas Meier. Ohne Abschlussblatt.',
    });
    expect(uncountedOf(i18n, { ...gone, approvedByName: '', workloadTenths: 0 })).toMatchObject({
      chip: 'Abgebrochen',
      text: 'Am 10.11.2026 abgemeldet. Ohne Abschlussblatt.',
    });
    expect(uncountedOf(i18n, { ...gone, reason: UncountedReason.UNCOUNTED_REASON_TRIAL }).chip).toBe('Schnuppern');
    expect(uncountedOf(i18n, { ...gone, reason: UncountedReason.UNCOUNTED_REASON_STUDY_TIME }).chip).toBe('Ohne WS');
    const excluded = {
      ...gone,
      reason: UncountedReason.UNCOUNTED_REASON_EXCLUDED,
      status: CompletionStatus.COMPLETION_STATUS_COMPLETED,
    };
    expect(uncountedOf(i18n, excluded)).toMatchObject({
      chip: 'Zählt nicht',
      text: 'Abgeschlossen. Dieses Modul zählt in keiner Summe.',
    });
  });
});

describe('the words around a report', () => {
  it('writes a band, one value and the school year', () => {
    expect(band(i18n, { minTenths: 185, maxTenths: 200 })).toBe('18,5–20');
    expect(band(i18n, { minTenths: 280, maxTenths: 280 })).toBe('28');
    expect(yearLabel(i18n, { year: 2026 }, { year: 2027 })).toBe('Schuljahr 2026/27');
    expect(yearLabel(i18n, undefined, undefined)).toBe('');
  });
});
