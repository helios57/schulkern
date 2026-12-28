import { inject } from '@angular/core';
import { CanActivateFn, Router, Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import datesCss from '../../../styles/dates.css' with { loader: 'file' };
import epochsCss from '../../../styles/epochs.css' with { loader: 'file' };
import modulesCss from '../../../styles/modules.css' with { loader: 'file' };
import planCss from '../../../styles/plan.css' with { loader: 'file' };
import reportsCss from '../../../styles/reports.css' with { loader: 'file' };
import requestsCss from '../../../styles/requests.css' with { loader: 'file' };
import rosterImportCss from '../../../styles/roster-import.css' with { loader: 'file' };
import specialCss from '../../../styles/special.css' with { loader: 'file' };
import calendarsCss from '../../../styles/calendars-and-colours.css' with { loader: 'file' };
import teacherCss from '../../../styles/teacher.css' with { loader: 'file' };
import { I18n } from '../../core/i18n/i18n';
import { officeOnly, officeOrTeacher, officeView, staffWeekOnly, teacherOrAdmin } from '../../core/people/office';
import { peopleDictionary } from '../../core/people/people.i18n';
import { adminOnly } from '../../core/settings/admin';
import { SessionStore } from '../../core/rpc/session.store';
import { loadStyles } from '../../core/styles';
import { DecideApi } from './decide/decide.api';
import { EpochsApi } from './epochs.api';
import { ExportsApi } from './exports/exports.api';
import { epochsDictionary } from './epochs.i18n';
import { EnrolmentsApi } from './office/enrolments.api';
import { EpochCopiesApi } from './office/epoch-copies.api';
import { CatalogImportApi } from './office/catalog-import.api';
import { DaySheetApi } from './office/day-sheet.api';
import { lastSheet } from './office/sheet-switch';
import { TeamDayApi } from './office/team-day.api';
import { KindsApi } from './office/kinds.api';
import { modulesDictionary, planDictionary } from './plan/plan.i18n';
import { ModulesApi } from './teacher/modules.api';
import { TeacherApi } from './teacher/teacher.api';
import { reportsDictionary } from './reports/reports.i18n';
import { specialDictionary } from './special/special.i18n';

/**
 * The office's /modules leads to the offerings of an epoch (slice 2A.7); /modules?view=all stays on
 * the module catalog (*Modulkatalog*), and a teacher always does.
 */
const officeToCatalog: CanActivateFn = (route) =>
  officeView(inject(SessionStore).view()) && !route.queryParamMap.has('view')
    ? inject(Router).parseUrl('/modules/catalog')
    : true;

/**
 * The epochs feature under /modules (ADR-24), loaded only when WhoAmI lists it: the module catalog of
 * slice 2A.2 (board Modules: the own modules and all modules of the school; board ModuleEdit: create
 * and edit; a school admin reaches the form at /modules/new and /modules/:id), the offering form of
 * slice 2A.4 at /modules/:id/offer (board OfferingEdit), the school admin's epochs of the year of
 * slice 2A.1 (board Epochs), and the office of slice 2A.7: the offerings of an epoch at
 * /modules/catalog (board Catalog), one offering at /modules/offerings/:id (board OfferingDetail) and
 * the school admin's offering for a teacher at /modules/offer (board OfferingEdit, office state), and
 * the enrolments of an epoch at /modules/enrolments (board Enrolments; slice 2B.6), and the school admin's one-time
 * import of modules and offerings at /modules/import (board ModuleImport; slice 2E.4), and *Tagblatt* of the office and the teachers at
 * /modules/daysheet (board DaySheet; slice 2E.6), and the students of a teacher in the school year at /modules/students (board Modules; slice
 * 2G.6).
 */
export const epochsRoutes: Routes = [
  {
    // *Tagblatt*, view *Team* (issue 565): the whole staff, also who has nothing else of the modules.
    path: 'daysheet/team',
    pathMatch: 'full',
    canMatch: [staffWeekOnly],
    providers: [TeamDayApi, DaySheetApi],
    resolve: {
      texts: () => inject(I18n).register('epochs', epochsDictionary),
      styles: () => loadStyles(calendarsCss, epochsCss, dailyCss, datesCss),
    },
    loadComponent: () => import('./office/team-day.page').then((m) => m.TeamDayPage),
  },
  {
    path: '',
    // The staff's area: for a family, whoever types the address, it matches nothing and ends on the start page (UJ-17.E7).
    canMatch: [officeOrTeacher],
    providers: [
      EpochsApi,
      ModulesApi,
      EnrolmentsApi,
      EpochCopiesApi,
      TeacherApi,
      DecideApi,
      KindsApi,
      ExportsApi,
      CatalogImportApi,
      DaySheetApi,
    ],
    resolve: {
      texts: () => inject(I18n).register('epochs', epochsDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      plan: () => inject(I18n).register('plan', planDictionary),
      styles: () => loadStyles(calendarsCss, epochsCss, planCss, modulesCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [officeOrTeacher],
        canActivate: [officeToCatalog],
        loadComponent: () => import('./teacher/modules.page').then((m) => m.ModulesPage),
      },
      {
        path: 'catalog',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./office/catalog.page').then((m) => m.CatalogPage),
      },
      {
        path: 'offering/:id',
        canMatch: [teacherOrAdmin],
        resolve: { styles: () => loadStyles(teacherCss, requestsCss) },
        loadComponent: () => import('./teacher/offering.page').then((m) => m.TeacherOfferingPage),
      },
      {
        path: 'enrolments',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./office/enrolments.page').then((m) => m.EnrolmentsPage),
      },
      {
        path: 'daysheet',
        canMatch: [officeOrTeacher],
        canActivate: [lastSheet],
        resolve: { styles: () => loadStyles(dailyCss) },
        loadComponent: () => import('./office/day-sheet.page').then((m) => m.DaySheetPage),
      },
      // Without an ID there is no offering: the list of them.
      { path: 'offerings', pathMatch: 'full', redirectTo: 'catalog' },
      {
        path: 'offerings/:id',
        canMatch: [officeOnly],
        resolve: { styles: () => loadStyles(teacherCss) },
        loadComponent: () => import('./office/offering-detail.page').then((m) => m.OfferingDetailPage),
      },
      {
        // For the school admin and whom she names (issue 559): the server says it, and the page tells everybody else that it is not for her.
        path: 'epochs',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./office/epochs.page').then((m) => m.EpochsPage),
      },
      // The children a copy takes along (issue 559; board TakenAlong): the server gives each the rows she may read.
      {
        path: 'taken/:epochId',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./office/taken-along.page').then((m) => m.TakenAlongPage),
      },
      // The special days (issue 562; board SpecialDays): the list, a new one and one by its ID.
      {
        path: 'special',
        canMatch: [officeOrTeacher],
        resolve: {
          special: () => inject(I18n).register('special', specialDictionary),
          styles: () => loadStyles(specialCss),
        },
        children: [
          {
            path: '',
            loadComponent: () => import('./special/special-days.page').then((m) => m.SpecialDaysPage),
          },
          { path: ':id', loadComponent: () => import('./special/special-day.page').then((m) => m.SpecialDayPage) },
        ],
      },
      {
        path: 'import',
        canMatch: [adminOnly],
        resolve: { styles: () => loadStyles(rosterImportCss) },
        loadComponent: () => import('./office/module-import.page').then((m) => m.ModuleImportPage),
      },
      {
        path: 'offer',
        canMatch: [adminOnly],
        loadComponent: () => import('./teacher/offering-edit.page').then((m) => m.OfferingEditPage),
      },
      // The students of a teacher in the school year (slice 2G.6): from *Meine Module*, and for the school admin from *Auswertungen*.
      {
        path: 'students',
        canMatch: [teacherOrAdmin],
        resolve: {
          reports: () => inject(I18n).register('reports', reportsDictionary),
          reportStyles: () => loadStyles(reportsCss),
        },
        loadComponent: () => import('./reports/teacher-year.page').then((m) => m.TeacherYearPage),
      },
      {
        path: 'new',
        canMatch: [teacherOrAdmin],
        loadComponent: () => import('./teacher/module-edit.page').then((m) => m.ModuleEditPage),
      },
      {
        path: ':id/offer',
        canMatch: [teacherOrAdmin],
        loadComponent: () => import('./teacher/offering-edit.page').then((m) => m.OfferingEditPage),
      },
      {
        path: ':id',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./teacher/module-edit.page').then((m) => m.ModuleEditPage),
      },
    ],
  },
];
