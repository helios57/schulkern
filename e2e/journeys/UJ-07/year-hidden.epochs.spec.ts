import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { PlanServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';
import { SchoolYearServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/school_year';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-07: outside the office and the staff who plan its epochs a school year in preparation does not exist (slice 11A.2a, REQ-CUST-GOV-062):
// its ID is an unknown ID, word for word. The leak test of every call and role is a Go test (UJ-07.E21).

const catalog = CatalogServiceDefinition;
const settings = SettingsServiceDefinition;
const schoolYear = SchoolYearServiceDefinition;
const plans = PlanServiceDefinition;
const coach = CoachServiceDefinition;

const olivia = seed.roster.students.find((s) => s.name === 'Olivia Nyffeler')!;

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** What a person hears of the ID of an epoch: how the planner answers it. */
async function planner(page: Page, server: Server, epochId: string): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await firstValueFrom(
      rpc.transport.request(plans, plans.methods.getWeekGrid, { studentId: '', epochId, view: undefined }),
    ).then(
      () => 'a week',
      (error: { code?: GrpcStatus; message?: string }) => `${error.code}:${error.message}`,
    );
  } finally {
    rpc.close();
  }
}

test.describe('UJ-07 the next school year is hidden', () => {
  test('outside the office the year in preparation does not exist, teachers read its epochs @UJ-07.E20', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let next: string;
    let epoch: string;
    try {
      const current = await firstValueFrom(admin.transport.request(settings, settings.methods.getSchoolSettings, {}));
      await firstValueFrom(
        admin.transport.request(settings, settings.methods.saveSchoolSettings, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: current.settings!.version,
          section: {
            $case: 'calendar',
            calendar: {
              yearId: '',
              firstDay: day(2027, 8, 16),
              lastDay: day(2028, 7, 7),
              holidays: [],
              released: false,
            },
          },
        }),
      );
      next = (await firstValueFrom(admin.transport.request(schoolYear, schoolYear.methods.getYearPreparation, {})))
        .preparation!.yearId;
      const saved = await firstValueFrom(
        admin.transport.request(catalog, catalog.methods.saveEpoch, {
          idempotencyKey: crypto.randomUUID(),
          id: '',
          yearId: next,
          overrideReason: '',
          message: '',
          dates: {
            firstDay: day(2027, 8, 16),
            lastDay: day(2027, 10, 8),
            enrolmentFirstDay: day(2027, 7, 5),
            enrolmentLastDay: day(2027, 7, 9),
            enrolmentClosesAt: '12:00',
            closingFirstDay: day(2027, 10, 4),
            closingLastDay: day(2027, 10, 8),
          },
        }),
      );
      epoch = saved.epoch!.id;
    } finally {
      admin.close();
    }

    // A teacher plans in it; she does not read the preparation of the children.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const teacher = await rawRpc(lukas.request, server.url);
    try {
      const { epochs } = await firstValueFrom(
        teacher.transport.request(coach, coach.methods.listCoachees, { epochId: '' }),
      );
      expect(epochs.map((e) => e.epoch!.id)).toContain(epoch);
    } finally {
      teacher.close();
    }
    // The page of the preparation is none for her: its address opens her start page.
    await lukas.goto('/school-year');
    await expect(lukas).toHaveURL('/');
    await expect(lukas.getByRole('heading', { level: 1 })).toBeVisible();
    await shot('UJ-07.E20', 'TeacherWeek', lukas);

    const people = {
      mother: seed.people.mirjam.email,
      student: olivia.email!,
      finance: seed.people.thomas.email,
      dpo: seed.people.marc.email,
      teacher: '',
    };
    for (const [who, email] of Object.entries(people)) {
      let person = lukas;
      if (email) {
        person = await newPage();
        if (who === 'finance' || who === 'dpo') await signIn(person, server, mail, email);
        else await signInByLink(person, server, mail, email);
        const unknown = await planner(person, server, crypto.randomUUID());
        expect(unknown, who).toMatch(/^\d+:/);
        expect(await planner(person, server, epoch), who).toBe(unknown);
      }
      const rpc = await rawRpc(person.request, server.url);
      try {
        await expect(
          firstValueFrom(rpc.transport.request(schoolYear, schoolYear.methods.getYearPreparation, {})),
          who,
        ).rejects.toMatchObject({ code: GrpcStatus.PERMISSION_DENIED });
        const seen = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
        expect(seen.settings!.nextCalendar?.yearId ?? '', who).toBe('');
      } finally {
        rpc.close();
      }
    }
  });
});
