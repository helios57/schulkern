import { inject } from '@angular/core';
import { CanMatchFn, LoadChildren, Routes } from '@angular/router';
import { SessionStore } from '../rpc/session.store';

/**
 * The features the frontend knows (ADR-24), each with its lazy route tree under /<name>. A feature
 * is reachable only when WhoAmI lists it (SCHULKERN_FEATURES on the server): otherwise its routes do
 * not match and its code is never downloaded. Empty until the first feature (epochs, phase 2).
 */
export const featureCatalog: Readonly<Record<string, LoadChildren>> = {};

/**
 * A match guard for one feature: WhoAmI lists it. On a deep link the guard runs before the shell's
 * resolver has asked WhoAmI, so it asks itself.
 */
export const featureOn =
  (name: string): CanMatchFn =>
  async () => {
    const session = inject(SessionStore);
    if (session.me() === null) await session.start();
    return session.features().includes(name);
  };

/** The routes of the catalog's features, for the signed-in shell's children. */
export function featureRoutes(catalog: Readonly<Record<string, LoadChildren>> = featureCatalog): Routes {
  return Object.entries(catalog).map(([name, loadChildren]) => ({
    path: name,
    canMatch: [featureOn(name)],
    loadChildren,
  }));
}
