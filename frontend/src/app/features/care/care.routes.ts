import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { loadStyles } from '../../core/styles';
import { CareApi } from './care.api';
import { careDictionary } from './care.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** The groups of the care, under /settings/care (slice 6C.0). */
export const careSettingsRoutes: Routes = [
  {
    path: '',
    providers: [CareApi],
    resolve: { care: () => inject(I18n).register('care', careDictionary), styles: () => loadStyles(dailyCss) },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./offers.page').then((m) => m.CareOffersPage),
  },
];
