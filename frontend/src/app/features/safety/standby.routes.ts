import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import assemblyCss from '../../../styles/assembly.css' with { loader: 'file' };
import attendanceCss from '../../../styles/attendance.css' with { loader: 'file' };
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { I18n } from '../../core/i18n/i18n';
import { loadStyles } from '../../core/styles';
import { alarmDictionary } from './alarm.i18n';
import { attendanceDictionary } from './attendance.i18n';

/** The running alarm without a network and without a session, under /standby (slice 7B.9). */
export const standbyRoutes: Routes = [
  {
    path: '',
    resolve: {
      texts: () => {
        const i18n = inject(I18n);
        return Promise.all([
          i18n.register('attendance', attendanceDictionary),
          i18n.register('alarm', alarmDictionary),
        ]);
      },
      styles: () => loadStyles(dailyCss, listsCss, attendanceCss, assemblyCss),
    },
    loadComponent: () => import('./standby.page').then((m) => m.StandbyPage),
  },
];
