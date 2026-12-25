import { inject } from '@angular/core';
import { Route, Routes } from '@angular/router';
import epochsCss from '../../../styles/epochs.css' with { loader: 'file' };
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import mealsCss from '../../../styles/meals.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import {
  asGuardian,
  guardianOnly,
  guardianStart,
  kitchenOnly,
  listReaders,
  mealStaffOnly,
  mealStaffStart,
  staffMealStart,
} from '../../core/people/office';
import { adminOnly } from '../../core/settings/admin';
import { OFFLINE_READY } from '../../core/shell/offline-ready';
import { loadStyles } from '../../core/styles';
import { KeptLists } from './kept-lists';
import { LunchApi } from './lunch.api';
import { MealsApi } from './meals.api';
import { MenuApi } from './menu.api';
import type { MenuPage } from './menu.page';
import { mealsDictionary } from './meals.i18n';

const texts = () => inject(I18n).register('meals', mealsDictionary);

/** *Mittagstisch* under /meals (feature meals, slice 3A.1): a guardian's own children, or every child for finance and the office. */
export const mealsRoutes: Routes = [
  {
    path: '',
    providers: [MealsApi, MenuApi],
    resolve: { texts, styles: () => loadStyles(mealsCss, dailyCss) },
    children: [
      {
        path: '',
        canMatch: [guardianStart],
        loadComponent: () => import('./family.page').then((m) => m.FamilyMealsPage),
      },
      {
        path: '',
        canMatch: [mealStaffStart],
        loadComponent: () => import('./office.page').then((m) => m.OfficeMealsPage),
      },
      // The staff's own and guest meals (slice 3A.4): every other staff role's page, and the overview of finance and the office.
      {
        path: '',
        canMatch: [staffMealStart],
        loadComponent: () => import('./staff.page').then((m) => m.StaffMealsPage),
      },
      // Where a notice about one's own child leads.
      {
        path: 'children',
        canActivate: [asGuardian('/meals')],
        loadComponent: () => import('./family.page').then((m) => m.FamilyMealsPage),
      },
      // The one-time import of the subscriptions (slice 3A.7), opened from the settings.
      {
        path: 'import',
        canMatch: [adminOnly],
        loadComponent: () => import('./import.page').then((m) => m.MealImportPage),
      },
      {
        path: 'staff',
        canMatch: [mealStaffOnly],
        loadComponent: () => import('./staff.page').then((m) => m.StaffMealsPage),
      },
      {
        path: 'menu',
        canMatch: [guardianOnly],
        loadComponent: () => import('./menu.page').then((m) => m.MenuPage),
      },
    ],
  },
];

/** The kitchen's area under /kitchen: its list (board Kitchen), its start page, and the weekly menu (board MenuPlan; slice 3A.4). */
export const kitchenRoutes: Routes = [
  {
    path: '',
    data: OFFLINE_READY,
    providers: [MealsApi, MenuApi, KeptLists],
    resolve: { texts, styles: () => loadStyles(mealsCss, dailyCss) },
    canMatch: [kitchenOnly],
    children: [
      { path: '', data: OFFLINE_READY, loadComponent: () => import('./kitchen.page').then((m) => m.KitchenPage) },
      {
        path: 'menu',
        // Typed dishes that are not saved hold the way until the kitchen has decided.
        canDeactivate: [afterLoading((page: MenuPage | null) => page?.mayLeave() ?? true)],
        loadComponent: () => import('./menu.page').then((m) => m.MenuPage),
      },
    ],
  },
];

const lunchPage: Route = {
  path: '',
  providers: [LunchApi],
  resolve: {
    texts: () => Promise.all([texts(), inject(I18n).register('lists', listsDictionary)]),
    styles: () => loadStyles(dailyCss, listsCss, mealsCss),
  },
  loadComponent: () => import('./lunch.page').then((m) => m.LunchPage),
};

/** *Anmeldungen Mittagessen* under /lunch (slice 7B.7): the lunch list of the office, the teachers, the care staff and the kitchen. */
export const lunchRoutes: Routes = [
  { ...lunchPage, canMatch: [listReaders] },
  { ...lunchPage, canMatch: [kitchenOnly] },
];

/** The head of an export card (sk-ex-head) stands in the sheet of the epochs. *Exporte* under /exports where the lunch is the only export of the view (slice 3A.6): finance's, and the office's without modules. */
export const mealExportRoutes: Routes = [
  {
    path: '',
    resolve: { texts, styles: () => loadStyles(epochsCss, mealsCss) },
    canMatch: [mealStaffOnly],
    loadComponent: () => import('./export.page').then((m) => m.MealExportPage),
  },
];

/** The view of the paired kitchen tablet (slice 3A.5): the kitchen list, without the menus' form. */
export const tabletRoutes: Routes = [
  {
    path: '',
    data: OFFLINE_READY,
    providers: [MealsApi, KeptLists],
    resolve: { texts, styles: () => loadStyles(mealsCss) },
    loadComponent: () => import('./kitchen.page').then((m) => m.KitchenPage),
  },
];
