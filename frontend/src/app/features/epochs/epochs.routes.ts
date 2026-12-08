import { inject } from '@angular/core';
import { CanActivateFn, Router, Routes } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { adminOnly } from '../../core/settings/admin';
import { SessionStore } from '../../core/rpc/session.store';
import { EpochsApi } from './epochs.api';
import { epochsDictionary } from './epochs.i18n';
import { ModulesApi } from './teacher/modules.api';
import { modulesDictionary } from './teacher/modules.i18n';

/** The school admin's /modules leads to the epochs of the year; everyone else stays on the module list. */
const adminToEpochs: CanActivateFn = () =>
  inject(SessionStore).view() === Role.ROLE_SCHOOL_ADMIN ? inject(Router).parseUrl('/modules/epochs') : true;

/**
 * The epochs feature under /modules (ADR-24), loaded only when WhoAmI lists it: the module catalog of
 * slice 2A.2 (board Modules: the own modules and all modules of the school; board ModuleEdit: create
 * and edit; a school admin reaches the form at /modules/new and /modules/:id), the offering form of
 * slice 2A.4 at /modules/:id/offer (board OfferingEdit) and the school admin's epochs of the year of
 * slice 2A.1 (board Epochs).
 */
export const epochsRoutes: Routes = [
  {
    path: '',
    providers: [EpochsApi, ModulesApi],
    resolve: {
      texts: () => inject(I18n).register('epochs', epochsDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        // The school admin starts at the epochs of the year until the office catalog arrives (slice 2A.7).
        canActivate: [adminToEpochs],
        loadComponent: () => import('./teacher/modules.page').then((m) => m.ModulesPage),
      },
      {
        path: 'epochs',
        canMatch: [adminOnly],
        loadComponent: () => import('./office/epochs.page').then((m) => m.EpochsPage),
      },
      { path: 'new', loadComponent: () => import('./teacher/module-edit.page').then((m) => m.ModuleEditPage) },
      {
        path: ':id/offer',
        loadComponent: () => import('./teacher/offering-edit.page').then((m) => m.OfferingEditPage),
      },
      { path: ':id', loadComponent: () => import('./teacher/module-edit.page').then((m) => m.ModuleEditPage) },
    ],
  },
];
