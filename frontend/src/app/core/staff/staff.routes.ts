import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import staffCss from '../../../styles/staff.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { loadStyles } from '../styles';
import { StaffApi } from './staff.api';
import { staffDictionary } from './staff.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const texts = {
  staff: () => inject(I18n).register('staff', staffDictionary),
  lists: () => inject(I18n).register('lists', listsDictionary),
  staffStyles: () => Promise.all([loadStyles(listsCss), loadStyles(staffCss)]),
};

/** The staff plan of the office (board StaffPlan, slice 7B.2), under /people/staff-plan. */
export const staffPlanRoutes: Routes = [
  {
    path: '',
    providers: [StaffApi],
    resolve: texts,
    children: [
      { path: '', pathMatch: 'full', loadComponent: () => import('./staff-plan.page').then((m) => m.StaffPlanPage) },
      {
        path: 'new',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./staff-member.page').then((m) => m.StaffMemberPage),
      },
      {
        path: ':id',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./staff-person.page').then((m) => m.StaffPersonPage),
      },
      {
        path: ':id/entry',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./staff-member.page').then((m) => m.StaffMemberPage),
      },
    ],
  },
];

/** *Mein Einsatz* of every member of the staff, under /my-staff-week. */
export const myStaffRoutes: Routes = [
  {
    path: '',
    providers: [StaffApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./my-week.page').then((m) => m.MyStaffWeekPage),
  },
];
