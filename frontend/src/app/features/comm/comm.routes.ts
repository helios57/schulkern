import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import commCss from '../../../styles/comm.css' with { loader: 'file' };
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { asGuardian, officeOrTeacher, officeView, viewIs } from '../../core/people/office';
import { loadStyles } from '../../core/styles';
import { CommApi } from './comm.api';
import { commDictionary } from './comm.i18n';
import { ConferencesApi } from './conferences.api';
import { Files } from './files';
import { ConsentsApi } from './consents.api';
import { PhoneApi } from './phone.api';
import { staffView, tabsOf } from './view';

/** *Post* for whoever has it (PROFILES §3): the families, teachers and the office. */
const postOnly = viewIs((role) => tabsOf(role).length > 0);

/** The conferences: the families book, the staff keep the slots. */
const conferences = viewIs((role) => tabsOf(role).some((t) => t.path === 'conferences'));

/** *Post* under /post (feature comm; boards Announcements, AnnouncementEdit, AnnouncementDetail, Conferences, PhoneList, Consents). */
export const commRoutes: Routes = [
  // Where a notice about one's own child leads, also from a view that has no *Post*.
  {
    path: 'conferences/children',
    canActivate: [asGuardian('/post/conferences')],
    loadComponent: () => import('./family-conferences.page').then((m) => m.FamilyConferencesPage),
  },
  {
    path: '',
    canMatch: [postOnly],
    providers: [CommApi, ConsentsApi, Files, PhoneApi],
    resolve: {
      texts: () => inject(I18n).register('comm', commDictionary),
      styles: () => loadStyles(commCss),
    },
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'announcements' },
      { path: 'announcements', loadComponent: () => import('./list.page').then((m) => m.AnnouncementsPage) },
      {
        path: 'announcements/new',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./edit.page').then((m) => m.AnnouncementEditPage),
      },
      {
        path: 'announcements/:id/edit',
        canMatch: [officeOrTeacher],
        loadComponent: () => import('./edit.page').then((m) => m.AnnouncementEditPage),
      },
      { path: 'announcements/:id', loadComponent: () => import('./detail.page').then((m) => m.AnnouncementPage) },
      {
        path: 'conferences',
        canMatch: [viewIs(staffView)],
        providers: [ConferencesApi],
        loadComponent: () => import('./teacher-conferences.page').then((m) => m.TeacherConferencesPage),
      },
      {
        path: 'conferences',
        canMatch: [conferences],
        providers: [ConferencesApi],
        loadComponent: () => import('./family-conferences.page').then((m) => m.FamilyConferencesPage),
      },
      {
        // Reached from the account (board Consents).
        path: 'consents',
        canMatch: [viewIs((role) => role === Role.ROLE_GUARDIAN)],
        loadComponent: () => import('./consents.page').then((m) => m.ConsentsPage),
      },
      {
        path: 'consents',
        canMatch: [viewIs(officeView)],
        loadComponent: () => import('./office-consents.page').then((m) => m.OfficeConsentsPage),
      },
      {
        path: 'phones',
        canMatch: [viewIs((role) => tabsOf(role).some((t) => t.path === 'phones'))],
        loadComponent: () => import('./phone-list.page').then((m) => m.PhoneListPage),
      },
    ],
  },
];
