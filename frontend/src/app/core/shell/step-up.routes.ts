import { Type, inject } from '@angular/core';
import { Route } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { OFFLINE_READY } from '../offline-mark';
import { stepUpDictionary } from './step-up.i18n';
import type { StepUpSheet } from './step-up.sheet';

/** The prompt for the second factor with its texts: it is there with both or not at all. */
export async function loadStepUp(i18n: I18n): Promise<Type<StepUpSheet>> {
  const [{ StepUpSheet }] = await Promise.all([import('./step-up.sheet'), i18n.register('stepUp', stepUpDictionary)]);
  return StepUpSheet;
}

/**
 * No page: OfflineReady loads it ahead with the pages that must be there without a network, once the first page has opened. An action that asks for the second factor
 * then finds it, also after a roll-out has taken its file away.
 */
export const stepUpAhead: Route = { data: OFFLINE_READY, loadComponent: () => loadStepUp(inject(I18n)) };
