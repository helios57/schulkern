import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import { I18n } from '../../core/i18n/i18n';
import { loadStyles } from '../../core/styles';
import { CareApi } from './care.api';
import { careDictionary } from './care.i18n';

/** The groups of the care, under /settings/care (slice 6C.0). */
export const careSettingsRoutes: Routes = [
  {
    path: '',
    providers: [CareApi],
    resolve: { care: () => inject(I18n).register('care', careDictionary), styles: () => loadStyles(dailyCss) },
    loadComponent: () => import('./offers.page').then((m) => m.CareOffersPage),
  },
];
