import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import familyCss from '../../../styles/family.css' with { loader: 'file' };
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { loadStyles } from '../styles';
import { familyDictionary } from './family.i18n';
import { PickupApi } from './pickup.api';

const texts = {
  family: () => inject(I18n).register('family', familyDictionary),
  // The names of the kinds of phone numbers.
  people: () => inject(I18n).register('people', peopleDictionary),
  styles: () => loadStyles(familyCss),
};

/** *Abholen* (slice 9B.2, board Guardians): who may collect which child, for the care staff and the office. */
export const pickupRoutes: Routes = [
  {
    path: '',
    providers: [PickupApi],
    resolve: texts,
    loadComponent: () => import('./pickup-list.page').then((m) => m.PickupListPage),
  },
];

/** *Familienänderungen* (slice 9B.2, board AddressChange): what finance looks at after a change in a family. */
export const familyChangeRoutes: Routes = [
  {
    path: '',
    resolve: texts,
    loadComponent: () => import('./family-changes.page').then((m) => m.FamilyChangesPage),
  },
];
