import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import assemblyCss from '../../../styles/assembly.css' with { loader: 'file' };
import attendanceCss from '../../../styles/attendance.css' with { loader: 'file' };
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { loadStyles } from '../../core/styles';
import { officeOnly } from '../../core/people/office';
import { OFFLINE_READY } from '../../core/offline-mark';
import { AlarmApi } from './alarm.api';
import { alarmDictionary } from './alarm.i18n';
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

const attendanceTexts = () => {
  const i18n = inject(I18n);
  return Promise.all([i18n.register('attendance', attendanceDictionary), i18n.register('alarm', alarmDictionary)]);
};

/** *Wer ist da*, under /attendance (slice 7B.3). */
export const attendanceRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    data: OFFLINE_READY,
    providers: [AttendanceApi, AlarmApi],
    resolve: { texts: attendanceTexts, styles: () => loadStyles(dailyCss, listsCss, attendanceCss) },
    loadComponent: () => import('./attendance.page').then((m) => m.AttendancePage),
  },
  // The assembly point (slice 7B.4): it is needed most when the network has gone, so its pages are there beforehand.
  {
    path: 'assembly',
    data: OFFLINE_READY,
    providers: [AlarmApi],
    resolve: { texts: attendanceTexts, styles: () => loadStyles(dailyCss, listsCss, attendanceCss, assemblyCss) },
    children: [
      {
        path: '',
        pathMatch: 'full',
        data: OFFLINE_READY,
        loadComponent: () => import('./assembly-start.page').then((m) => m.AssemblyStartPage),
      },
      { path: ':id', data: OFFLINE_READY, loadComponent: () => import('./assembly.page').then((m) => m.AssemblyPage) },
    ],
  },
  // Its log is the office's.
  {
    path: 'alarms',
    providers: [AlarmApi],
    canMatch: [officeOnly],
    resolve: { texts: attendanceTexts, styles: () => loadStyles(dailyCss, listsCss, attendanceCss) },
    children: [
      { path: '', pathMatch: 'full', loadComponent: () => import('./alarm-log.page').then((m) => m.AlarmLogsPage) },
      { path: ':id', loadComponent: () => import('./alarm-log.page').then((m) => m.AlarmLogPage) },
    ],
  },
];
