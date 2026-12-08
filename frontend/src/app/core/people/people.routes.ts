import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from './people.i18n';
import { PeopleApi } from './people.api';
import { RosterApi } from './roster.api';

// The texts are there before the first page renders.
const texts = { texts: () => inject(I18n).register('people', peopleDictionary) };

/**
 * The office's area (slice 1A.1): the dashboard (board Dashboard) and the people (boards People,
 * PersonDetail, PersonEdit) and the roster import (board RosterImport, slice 1A.4). Loaded lazily and only for the office's view (labels.ts, officeOnly).
 */
export const overviewRoutes: Routes = [
  {
    path: '',
    providers: [PeopleApi, RosterApi],
    resolve: texts,
    loadComponent: () => import('./dashboard.page').then((m) => m.DashboardPage),
  },
];

export const peopleRoutes: Routes = [
  {
    path: '',
    providers: [PeopleApi, RosterApi],
    resolve: texts,
    children: [
      { path: '', pathMatch: 'full', loadComponent: () => import('./people.page').then((m) => m.PeoplePage) },
      { path: 'new', loadComponent: () => import('./person-new.page').then((m) => m.PersonNewPage) },
      { path: 'import', loadComponent: () => import('./roster-import.page').then((m) => m.RosterImportPage) },
      { path: ':id', loadComponent: () => import('./person.page').then((m) => m.PersonPage) },
      { path: ':id/edit', loadComponent: () => import('./person-edit.page').then((m) => m.PersonEditPage) },
      {
        path: ':id/guardians/:guardian',
        loadComponent: () => import('./guardian-rights.page').then((m) => m.GuardianRightsPage),
      },
    ],
  },
];
