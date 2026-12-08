import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../../core/i18n/i18n';
import { adminOnly } from '../../core/settings/admin';
import { EpochsApi } from './epochs.api';
import { epochsDictionary } from './epochs.i18n';

/**
 * The epochs feature under /modules (ADR-24), loaded only when WhoAmI lists it. Slice 2A.1 brings the
 * school admin's epochs of the year (board Epochs); /modules leads there until the catalog of
 * offerings arrives (slice 2A.7).
 */
export const epochsRoutes: Routes = [
  {
    path: '',
    providers: [EpochsApi],
    resolve: { texts: () => inject(I18n).register('epochs', epochsDictionary) },
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'epochs' },
      {
        path: 'epochs',
        canMatch: [adminOnly],
        loadComponent: () => import('./office/epochs.page').then((m) => m.EpochsPage),
      },
    ],
  },
];
