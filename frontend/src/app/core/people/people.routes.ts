import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import calendarsCss from '../../../styles/calendars-and-colours.css' with { loader: 'file' };
import classesCss from '../../../styles/classes.css' with { loader: 'file' };
import datesCss from '../../../styles/dates.css' with { loader: 'file' };
import invitationsCss from '../../../styles/invitations.css' with { loader: 'file' };
import peopleCss from '../../../styles/people.css' with { loader: 'file' };
import rosterImportCss from '../../../styles/roster-import.css' with { loader: 'file' };
import familyCss from '../../../styles/family.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { familyDictionary } from '../family/family.i18n';
import { PickupApi } from '../family/pickup.api';
import { I18n } from '../i18n/i18n';
import { ListsApi } from '../lists/lists.api';
import { listsDictionary } from '../lists/lists.i18n';
import { loadStyles } from '../styles';
import { peopleDictionary } from './people.i18n';
import { AuditApi } from './audit.api';
import { PeopleApi } from './people.api';
import { RosterApi } from './roster.api';

/** What is typed about a conference or a call is asked for before the page goes (slice 9B.45). */
const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

// The texts and styles are there before the first page renders.
const texts = {
  texts: () => inject(I18n).register('people', peopleDictionary),
  // The tabs of the area, and the contact persons of a child.
  lists: () => inject(I18n).register('lists', listsDictionary),
  styles: () => loadStyles(peopleCss),
};

/**
 * The office's area (slice 1A.1): the dashboard (board Dashboard) and the people (boards People,
 * PersonDetail, PersonEdit), the roster import (board RosterImport, slice 1A.4), the invitation waves
 * (board Invitations, slice 1A.7) and the classes and coaches (board Classes, slice 1A.8). Loaded lazily
 * and only for the office's view (labels.ts, officeOnly).
 */
export const overviewRoutes: Routes = [
  {
    path: '',
    providers: [PeopleApi, RosterApi],
    resolve: texts,
    loadComponent: () => import('./dashboard.page').then((m) => m.DashboardPage),
  },
];

/** The pages that show a pickup restriction (slice 9B.2). */
const familyTexts = {
  family: () => inject(I18n).register('family', familyDictionary),
  familyStyles: () => loadStyles(familyCss),
};

export const peopleRoutes: Routes = [
  {
    path: '',
    providers: [ListsApi, PeopleApi, RosterApi, PickupApi],
    resolve: texts,
    children: [
      { path: '', pathMatch: 'full', loadComponent: () => import('./people.page').then((m) => m.PeoplePage) },
      { path: 'new', loadComponent: () => import('./person-new.page').then((m) => m.PersonNewPage) },
      {
        path: 'import',
        resolve: { styles: () => loadStyles(rosterImportCss) },
        loadComponent: () => import('./roster-import.page').then((m) => m.RosterImportPage),
      },
      {
        path: 'classes',
        resolve: { styles: () => loadStyles(classesCss) },
        loadComponent: () => import('./classes.page').then((m) => m.ClassesPage),
      },
      {
        path: 'invitations',
        resolve: { styles: () => loadStyles(invitationsCss) },
        loadComponent: () => import('./invitations.page').then((m) => m.InvitationsPage),
      },
      // The calendars of other people (slice 5A.4, board PersonCalendars).
      {
        path: 'calendars',
        resolve: { styles: () => loadStyles(calendarsCss) },
        loadComponent: () => import('./person-calendars').then((m) => m.PersonCalendars),
      },
      // The staff plan (slice 7B.2, board StaffPlan).
      { path: 'staff-plan', loadChildren: () => import('../staff/staff.routes').then((m) => m.staffPlanRoutes) },
      // The pickup restrictions (slice 9B.2, board PickupRestrictions).
      {
        path: 'restrictions',
        resolve: familyTexts,
        loadComponent: () => import('../family/restrictions.page').then((m) => m.RestrictionsPage),
      },
      {
        path: ':id',
        // Where a member of the staff works (sk-staff-places).
        resolve: { ...familyTexts, styles: () => loadStyles(datesCss, familyCss) },
        canDeactivate: [mayLeave],
        loadComponent: () => import('./person.page').then((m) => m.PersonPage),
      },
      { path: ':id/edit', loadComponent: () => import('./person-edit.page').then((m) => m.PersonEditPage) },
      {
        path: ':id/guardians/:guardian',
        resolve: familyTexts,
        loadComponent: () => import('./guardian-rights.page').then((m) => m.GuardianRightsPage),
      },
    ],
  },
];

/** A student's page for a teacher, read-only (board PersonDetail, slice 2D.16): /student/:id, the teacher's view. */
export const studentReadRoutes: Routes = [
  {
    path: ':id',
    providers: [PeopleApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./person-read.page').then((m) => m.PersonReadPage),
  },
];

/** The audit trail (board AuditTrail, slice 1B.3): the school admin's and the DPO's view (auditOnly). */
export const auditRoutes: Routes = [
  {
    path: '',
    providers: [AuditApi],
    resolve: texts,
    loadComponent: () => import('./audit.page').then((m) => m.AuditPage),
  },
];
