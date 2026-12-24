import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import attendanceCss from '../../../styles/attendance.css' with { loader: 'file' };
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { loadStyles } from '../../core/styles';
import { AttendanceApi } from './attendance.api';
import { attendanceDictionary } from './attendance.i18n';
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

/** *Wer ist da*, under /attendance (slice 7B.3). */
export const attendanceRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [AttendanceApi],
    resolve: {
      attendance: () => inject(I18n).register('attendance', attendanceDictionary),
      styles: () => loadStyles(dailyCss, listsCss, attendanceCss),
    },
    loadComponent: () => import('./attendance.page').then((m) => m.AttendancePage),
  },
];
