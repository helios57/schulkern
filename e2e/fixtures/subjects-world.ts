import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import { SelfModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/self_modules';
import {
  YearReportStart,
  YearReportTemplateServiceDefinition,
} from '../../frontend/src/gen/schulkern/learning/v1/year_report_template';
import { NORA } from './coach';
import { ATTENDED, UPGRADED } from './completions';
import type { Server } from './harness';
import type { Mail } from './mail';
import { type Lesson, type ModulesWorld, type Planning, modulesWorld } from './modules-world';
import type { RawRpc } from './rpc';
import { epochOf } from './warnings';
import { createTemplate, getTemplate, setFacts, setTeam } from './year-report';

/**
 * Nora's year for her report by subject (UJ-02 S17, S97, S98, E96; milestone 6B, precondition 6): modules of three subjects with completion sheets, the
 * *Klassenrat*, which does not count, her study time and an approved self module, and the template *Oberstufe · Lernwil* from the starting
 * template *Nach Fächern*, called *Ausbildungsbericht*, with Lukas Meier's coachees and Petra Lang in its team.
 */
export const NORA_NAME = NORA.name;
export const SOLAR = 'Solar-Wetterstation';

const nora = [NORA_NAME];

export const YEAR: readonly Lesson[] = [
  {
    title: 'Algebra',
    subject: 'Mathematik',
    teacher: 'Lukas Meier',
    epochs: [1],
    students: nora,
    sheet: { [NORA_NAME]: 'Rechnet sicher mit Unbekannten.' },
  },
  {
    title: 'Geometrie',
    subject: 'Mathematik',
    teacher: 'Simon Hunziker',
    epochs: [2],
    students: nora,
    sheet: { [NORA_NAME]: 'Konstruiert genau.' },
    status: UPGRADED,
  },
  {
    title: 'Deutsch: Rechtschreibung',
    subject: 'Deutsch',
    teacher: 'Petra Lang',
    epochs: [2, 3],
    students: nora,
    sheet: { [NORA_NAME]: 'Schreibt fast ohne Fehler.' },
  },
  {
    title: 'Conversation',
    subject: 'Französisch',
    teacher: 'Daniel Ryser',
    epochs: [4],
    students: nora,
    sheet: { [NORA_NAME]: 'Spricht gerne.' },
    status: ATTENDED,
  },
  {
    title: 'Klassenrat',
    subject: '',
    teacher: 'Lukas Meier',
    epochs: [1],
    students: nora,
    sheet: { [NORA_NAME]: '' },
    uncounted: true,
  },
  {
    title: 'Lernzeit',
    subject: '',
    teacher: 'Lukas Meier',
    epochs: [1],
    students: nora,
    kind: ModuleKind.MODULE_KIND_STUDY_TIME,
  },
];

/** The template *Oberstufe · Lernwil* by subjects. */
export async function bySubjects(admin: RawRpc): Promise<string> {
  const id = await createTemplate(admin, 'Oberstufe', 'Lernwil', YearReportStart.YEAR_REPORT_START_SUBJECTS);
  await setTeam(admin, id, ['Lukas Meier', 'Petra Lang']);
  const svc = YearReportTemplateServiceDefinition;
  await firstValueFrom(
    admin.transport.request(svc, svc.methods.saveYearReportTemplate, {
      idempotencyKey: crypto.randomUUID(),
      templateId: id,
      rowVersion: (await getTemplate(admin, id)).rowVersion,
      title: 'Ausbildungsbericht',
      guide: undefined,
      enclosesOverview: undefined,
      visibleFrom: undefined,
      tellFamilies: false,
    }),
  );
  return id;
}

/** Nora's self module of Epoch 2, entered and approved by the school admin. */
async function selfModule(admin: RawRpc, w: ModulesWorld): Promise<void> {
  const self = SelfModuleServiceDefinition;
  const studentId = w.ids.get(NORA_NAME)!;
  const made = await firstValueFrom(
    admin.transport.request(self, self.methods.proposeSelfModule, {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      epochId: (await epochOf(admin, 2)).id,
      fields: { title: SOLAR, goals: 'Strom messen', commitments: '', workloadTenths: 15, weekday: 0, window: 0 },
    }),
  );
  await firstValueFrom(
    admin.transport.request(self, self.methods.decideSelfModule, {
      idempotencyKey: crypto.randomUUID(),
      id: made.selfModule!.id,
      approve: true,
      comment: '',
    }),
  );
}

export async function subjectsWorld(
  server: Server,
  office: Page,
  mail: Mail,
  day: string,
  lessons: readonly Lesson[] = YEAR,
  planning: Planning = {},
): Promise<ModulesWorld> {
  return modulesWorld(server, office, mail, lessons, day, {
    ...planning,
    after: async (admin, w) => {
      await setFacts(admin, w.ids.get(NORA_NAME)!, {
        sex: 'F',
        birthDate: { year: 2012, month: 3, day: 14 },
        enteredOn: { year: 2024, month: 8, day: 19 },
      });
      await selfModule(admin, w);
      await planning.after?.(admin, w);
    },
    template: planning.template ?? bySubjects,
  });
}
