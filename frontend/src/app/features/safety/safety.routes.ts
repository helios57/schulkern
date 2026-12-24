import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { loadStyles } from '../../core/styles';
import { safetyDictionary } from './safety.i18n';
import { TemplatesApi } from './templates.api';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** The prepared urgent messages, under /settings/broadcasts (slice 6C.0). */
export const safetySettingsRoutes: Routes = [
  {
    path: '',
    providers: [TemplatesApi],
    resolve: {
      safety: () => inject(I18n).register('safety', safetyDictionary),
      styles: () => loadStyles(dailyCss),
    },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./templates.page').then((m) => m.BroadcastTemplatesPage),
  },
];
