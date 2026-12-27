import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import formCss from '../../../styles/family-form.css' with { loader: 'file' };
import healthCss from '../../../styles/health.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import type { DiagnosisPage } from '../../features/health/diagnosis.page';
import { afterLoading } from '../after-loading';
import { ChildListsApi } from '../child-lists/child-lists.api';
import { childListsDictionary } from '../child-lists/child-lists.i18n';
import { I18n } from '../i18n/i18n';
import { officeOnly, officeOrTeacher } from '../people/office';
import { settingsDictionary } from '../settings/settings.i18n';
import { featureOn } from '../shell/features';
import { loadStyles } from '../styles';
import { ListsApi } from './lists.api';
import { listsDictionary } from './lists.i18n';

/** The texts and the styles of the feature health for its pages among the lists. */
const healthTexts = {
  health: () => {
    const i18n = inject(I18n);
    return import('../../features/health/health.i18n').then((m) => i18n.register('health', m.healthDictionary));
  },
  healthStyles: () => loadStyles(healthCss),
};

/** What is typed is asked for before the page goes. */
const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** The lists of the children (REQ-CUST-GOV-049 to -051, -065; boards ContactList, ClassList, CoachList and
 * ContactRoles): every teacher's and the office's, the coach list also the care staff's; the roles: the office's. */
export const listsRoutes: Routes = [
  {
    path: '',
    providers: [ListsApi],
    resolve: {
      texts: () => inject(I18n).register('lists', listsDictionary),
      styles: () => loadStyles(listsCss),
    },
    children: [
      {
        path: 'phones',
        canMatch: [officeOrTeacher],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./phones.page').then((m) => m.PhonesPage),
      },
      {
        path: 'classes',
        canMatch: [officeOrTeacher],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./class-list.page').then((m) => m.ClassListPage),
      },
      {
        path: 'coaches',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./coach-list.page').then((m) => m.CoachListPage),
      },
      // What the families allow (slice 9B.20, board Allowed): the care staff's too.
      { path: 'allowed', loadChildren: () => import('../permissions/permissions.routes').then((m) => m.allowedRoutes) },
      // The lists the team puts together itself (slice 9B.21, board ChildLists): the care staff's too.
      {
        path: 'own',
        providers: [ChildListsApi],
        canDeactivate: [mayLeave],
        resolve: {
          childlists: () => inject(I18n).register('childlists', childListsDictionary),
          formStyles: () => loadStyles(formCss),
        },
        loadComponent: () => import('../child-lists/child-list.page').then((m) => m.ChildListPage),
      },
      // The emergency list of the feature health (slice 9B.16), beside the lists it belongs to.
      {
        path: 'emergency',
        canMatch: [featureOn('health')],
        resolve: healthTexts,
        loadComponent: () => import('../../features/health/emergency-list.page').then((m) => m.EmergencyListPage),
      },
      // The diagnoses of the same feature (slice 9B.17): the list, and what stands about one child.
      {
        path: 'diagnoses',
        canMatch: [featureOn('health')],
        resolve: healthTexts,
        children: [
          {
            path: '',
            pathMatch: 'full',
            loadComponent: () => import('../../features/health/diagnoses.page').then((m) => m.DiagnosesPage),
          },
          {
            path: ':id',
            canDeactivate: [afterLoading((page: DiagnosisPage | null) => page?.mayLeave() ?? true)],
            loadComponent: () => import('../../features/health/diagnosis.page').then((m) => m.DiagnosisPage),
          },
        ],
      },
      {
        path: 'roles',
        canMatch: [officeOnly],
        // The texts of a refused save.
        resolve: { settings: () => inject(I18n).register('settings', settingsDictionary) },
        loadComponent: () => import('./roles.page').then((m) => m.RolesPage),
      },
    ],
  },
];
