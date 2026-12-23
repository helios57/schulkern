import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import loginsCss from '../../../styles/logins.css' with { loader: 'file' };
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { asGuardian, auditOnly, familyStart, officeOrTeacher, officeView, viewIs } from '../../core/people/office';
import { peopleDictionary } from '../../core/people/people.i18n';
import { adminOnly } from '../../core/settings/admin';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { loadStyles } from '../../core/styles';
import { LoginsApi } from './logins.api';
import { loginsDictionary } from './logins.i18n';

/** Asks before typed logins are lost. */
const mayLeave = (page: { mayLeave(): Promise<boolean> | boolean }) => page.mayLeave();

const staffStart = viewIs((role) => officeView(role) || role === Role.ROLE_TEACHER);

/** The children's logins for external services under /logins (issue 398; boards Logins, LoginEntry, LoginServices, LoginLog), loaded only while the feature is on. */
export const loginsRoutes: Routes = [
  {
    path: '',
    providers: [LoginsApi],
    resolve: {
      texts: () => inject(I18n).register('logins', loginsDictionary),
      lists: () => inject(I18n).register('lists', listsDictionary),
      // The names of the roles, and the texts of the save note.
      people: () => inject(I18n).register('people', peopleDictionary),
      settings: () => inject(I18n).register('settings', settingsDictionary),
      styles: () => loadStyles(loginsCss, listsCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [familyStart],
        loadComponent: () => import('./family.page').then((m) => m.FamilyLoginsPage),
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [staffStart],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./overview.page').then((m) => m.LoginsPage),
      },
      // Where the notice about a changed login leads.
      {
        path: 'children',
        canActivate: [asGuardian('/logins')],
        loadComponent: () => import('./family.page').then((m) => m.FamilyLoginsPage),
      },
      {
        path: 'enter',
        canMatch: [officeOrTeacher],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./entry.page').then((m) => m.LoginEntryPage),
      },
      {
        path: 'services',
        canMatch: [adminOnly],
        loadComponent: () => import('./services.page').then((m) => m.LoginServicesPage),
      },
      {
        path: 'log',
        canMatch: [auditOnly],
        loadComponent: () => import('./log.page').then((m) => m.LoginLogPage),
      },
    ],
  },
];
