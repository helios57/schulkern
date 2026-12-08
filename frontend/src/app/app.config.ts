import {
  ApplicationConfig,
  inject,
  provideAppInitializer,
  provideBrowserGlobalErrorListeners,
  provideZonelessChangeDetection,
} from '@angular/core';
import { provideRouter } from '@angular/router';
import { routes } from './app.routes';
import { I18n } from './core/i18n/i18n';
import { School } from './core/school';
import { shellDictionary } from './core/shell/shell.i18n';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideZonelessChangeDetection(),
    provideRouter(routes),
    // The shell's texts and the school's name are loaded before the first render, so no key and no
    // empty heading is ever shown.
    provideAppInitializer(() =>
      Promise.all([inject(I18n).register('shell', shellDictionary), inject(School).load()]).then(() => undefined),
    ),
  ],
};
