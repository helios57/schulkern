import { inject } from '@angular/core';
import { CanMatchFn, Routes } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import healthCss from '../../../styles/health.css' with { loader: 'file' };
import peopleCss from '../../../styles/people.css' with { loader: 'file' };
import { I18n } from '../../core/i18n/i18n';
import { familyOnly, teacherOnly } from '../../core/people/office';
import { peopleDictionary } from '../../core/people/people.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { adminOnly } from '../../core/settings/admin';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { loadStyles } from '../../core/styles';
import { HealthApi } from './health.api';
import { healthDictionary } from './health.i18n';

/** A match guard for the access log: the chosen view is the data protection officer's, the school admin has none (PROFILES §3). */
const dpoOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_DPO_AUDITOR;
};

/** The feature health under /health (milestone 6A; boards HealthProfile, EmergencyCard, HealthAccessLog), loaded only while it is on. */
export const healthRoutes: Routes = [
  {
    path: '',
    providers: [HealthApi],
    resolve: {
      texts: () => inject(I18n).register('health', healthDictionary),
      // The labels of the grades, and the texts of the save note.
      people: () => inject(I18n).register('people', peopleDictionary),
      settings: () => inject(I18n).register('settings', settingsDictionary),
      styles: () => loadStyles(healthCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [familyOnly],
        loadComponent: () => import('./profile.page').then((m) => m.HealthProfilePage),
      },
      {
        path: 'cards',
        canMatch: [teacherOnly],
        children: [
          { path: '', loadComponent: () => import('./cards.page').then((m) => m.EmergencyCardsPage) },
          { path: ':id', loadComponent: () => import('./card.page').then((m) => m.EmergencyCardPage) },
        ],
      },
      {
        path: 'emergency',
        canMatch: [teacherOnly],
        loadComponent: () => import('./emergency.page').then((m) => m.EmergencyPage),
      },
      {
        path: 'case/:id',
        canMatch: [adminOnly],
        loadComponent: () => import('./case.page').then((m) => m.SingleCasePage),
      },
      {
        path: 'flags',
        canMatch: [adminOnly],
        loadComponent: () => import('./flags.page').then((m) => m.SafetyFlagsPage),
      },
      {
        path: 'access',
        canMatch: [dpoOnly],
        resolve: { styles: () => loadStyles(peopleCss) }, // the filters of the audit trail
        loadComponent: () => import('./access.page').then((m) => m.HealthAccessPage),
      },
    ],
  },
];
