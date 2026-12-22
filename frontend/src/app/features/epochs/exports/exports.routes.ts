import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import epochsCss from '../../../../styles/epochs.css' with { loader: 'file' };
import personCalendarsCss from '../../../../styles/person-calendars.css' with { loader: 'file' };
import { I18n } from '../../../core/i18n/i18n';
import { officeOnly } from '../../../core/people/office';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { loadStyles } from '../../../core/styles';
import { epochsDictionary } from '../epochs.i18n';
import { modulesDictionary } from '../teacher/modules.i18n';
import { ExportsApi } from './exports.api';

/** The office's *Exporte* under /exports (slice 2E.1; board Exports), loaded only while the epochs feature is on. */
export const exportsRoutes: Routes = [
  {
    path: '',
    providers: [ExportsApi],
    resolve: {
      texts: () => inject(I18n).register('epochs', epochsDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      styles: () => loadStyles(personCalendarsCss, epochsCss),
    },
    canMatch: [officeOnly],
    loadComponent: () => import('./exports.page').then((m) => m.ExportsPage),
  },
];
