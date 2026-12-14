import type { Page } from '@playwright/test';
import type { Server } from './harness';
import { signInByLinks, useSession } from './login';
import type { Mail } from './mail';
import { askFor } from './places';
import { JOURNEY_DAY, searchWorld, type PlannerWorld } from './planner';
import { rawRpc } from './rpc';
import { seed, type RosterStudent } from './seed';
import { moveWindow } from './warnings';

/**
 * The world of milestone 2B.6 (UJ-02.S9, UJ-17.S38, S39, S68): Robotik-Labor (Tue W4, max. 8), eleven students
 * who ask for a place, and the draw that runs by itself at the close of the window (Fri 09.10., 18:00). The
 * students' pages stay open, so a test reads what each of them is told. Everything goes through the domain
 * services as the school admin or as the student herself (AGENTS.md §6.8).
 */
export interface DrawnWorld {
  world: PlannerWorld;
  /** The eleven who asked, with their pages. */
  asked: { student: RosterStudent; page: Page }[];
  /** Students with a login who did not ask. */
  others: RosterStudent[];
}

/** The students with a login, in the order of the roster, who are no persona. */
export function loginStudents(): RosterStudent[] {
  return seed.roster.students.filter((s) => s.email && !s.persona && s.status === 'ACTIVE');
}

/**
 * The school admin's page (`page`) is signed in; the clock is the journey's day; nothing is drawn yet. `rules` may
 * return the offering every student names as her alternative to Robotik-Labor ('' or nothing for none).
 */
export async function askedForRobotik(
  page: Page,
  newPage: () => Promise<Page>,
  server: Server,
  mail: Mail,
  rules: (admin: Awaited<ReturnType<typeof rawRpc>>, world: PlannerWorld) => Promise<string | void> = async () => {},
): Promise<DrawnWorld> {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const admin = await rawRpc(page.request, server.url);
  let world: PlannerWorld;
  let alternative: string | void;
  try {
    world = await searchWorld(admin);
    // Saving the epoch queues the draw for the close of its window (Fri 09.10., 18:00).
    await moveWindow(admin, 2, '2026-09-28', '2026-10-09');
    alternative = await rules(admin, world);
  } finally {
    admin.close();
  }
  const all = loginStudents();
  // Promise.all keeps roster order; the draw order depends on the seed and student IDs, not request arrival.
  const asked = await Promise.all(all.slice(0, 11).map(async (student) => ({ student, page: await newPage() })));
  await signInByLinks(
    asked.map(({ student, page: studentPage }) => ({ page: studentPage, email: student.email })),
    server,
    mail,
  );
  await Promise.all(
    asked.map(({ page: studentPage }) => askFor(studentPage, server, world.offerings['robotik']!, alternative || '')),
  );
  return { world, asked, others: all.slice(11) };
}

/** The window closes: the job draws, nobody starts anything. */
export async function windowCloses(server: Server): Promise<void> {
  await server.clock.set('2026-10-09T18:00:00+02:00');
  await server.quiesce();
}
