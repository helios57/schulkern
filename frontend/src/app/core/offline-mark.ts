/**
 * The mark of a page that has to open without a network (issue 399): `data: OFFLINE_READY` on its route and on every route above it. While the
 * device is connected its code, texts and stylesheets are loaded ahead, for whoever may open it (OfflineReady). The resolvers of a marked
 * route load texts and stylesheets only: they run ahead too.
 */
export const OFFLINE_READY = { offlineReady: true } as const;
