import {
  ApplicationConfig,
  inject,
  provideAppInitializer,
  provideBrowserGlobalErrorListeners,
  provideZonelessChangeDetection,
} from '@angular/core';
import { provideRouter } from '@angular/router';
import { routes } from './app.routes';
import { Appearance } from './core/appearance/appearance';
import { I18n } from './core/i18n/i18n';
import { School } from './core/school';
import { shellDictionary } from './core/shell/shell.i18n';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideZonelessChangeDetection(),
    provideRouter(routes),
    // The shell's texts and the school's name are loaded before the first render, so no key and no
    // empty heading is ever shown. The appearance follows the system's scheme from the start.
    provideAppInitializer(() => {
      const appearance = inject(Appearance);
      const school = inject(School);
      return Promise.all([inject(I18n).register('shell', shellDictionary), school.load()]).then(() =>
        appearance.begin(school.locales(), school.defaultLocale()),
      );
    }),
  ],
};
