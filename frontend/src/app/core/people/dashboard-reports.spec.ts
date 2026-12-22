import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { describe, expect, it } from 'vitest';
import { GetDashboardResponse } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { DashboardPage } from './dashboard.page';
import { peopleDictionary } from './people.i18n';
import { PeopleApi } from './people.api';
import { RosterApi } from './roster.api';

// *Übersicht* with the reports (slices 2G.3 and 2G.6): the link stands only for who can open it, and a module that does not count reads so.
async function text(view: Role): Promise<HTMLElement> {
  const entry = (id: string, action: string) => ({
    id,
    action,
    after: 'KLA-001 Klassenrat',
    actorName: 'Karin Tobler',
  });
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { view: signal(view), features: signal(['epochs']), me: signal(null) } },
      {
        provide: PeopleApi,
        useValue: {
          changes: signal(0),
          dashboard: () =>
            Promise.resolve(
              GetDashboardResponse.fromPartial({
                auditVisible: true,
                recentAudit: [
                  entry('1', 'MODULE_NOT_COUNTED'),
                  entry('2', 'MODULE_COUNTED'),
                  entry('3', 'MODULE_ARCHIVED'),
                ],
              }),
            ),
        },
      },
      { provide: RosterApi, useValue: { changes: signal(0), latest: () => Promise.resolve(undefined) } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('people', peopleDictionary);
  const fixture = TestBed.createComponent(DashboardPage);
  for (let round = 0; round < 6; round++) {
    fixture.detectChanges();
    await fixture.whenStable();
  }
  return fixture.nativeElement as HTMLElement;
}

describe('the dashboard with the reports', () => {
  it('has the link for the school admin and none for the secretary', async () => {
    expect((await text(Role.ROLE_SCHOOL_ADMIN)).querySelector('[data-e2e="people.dashboard.reports"]')).not.toBeNull();
    TestBed.resetTestingModule();
    expect((await text(Role.ROLE_SECRETARY)).querySelector('[data-e2e="people.dashboard.reports"]')).toBeNull();
  });

  it('tells a module that does not count from an archived one', async () => {
    const page = (await text(Role.ROLE_SCHOOL_ADMIN)).textContent!.replace(/\s+/g, ' ');
    for (const part of ['zählt nicht', 'zählt wieder', 'archiviert']) expect(page.toLowerCase()).toContain(part);
  });
});
