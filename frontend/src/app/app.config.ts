import {
  ApplicationConfig,
  inject,
  provideAppInitializer,
  provideBrowserGlobalErrorListeners,
  provideZonelessChangeDetection,
} from '@angular/core';
import { provideRouter, withNavigationErrorHandler, withRouterConfig } from '@angular/router';
import { routes } from './app.routes';
import { AuthService } from './core/auth/auth.service';
import { Appearance } from './core/appearance/appearance';
import { I18n } from './core/i18n/i18n';
import { NavigationNote } from './core/navigation-note';
import { School } from './core/school';
import { shellDictionary } from './core/shell/shell.i18n';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideZonelessChangeDetection(),
    // A page that does not open leaves the one she is on, with a word why; a navigation that failed is no uncaught error then.
    provideRouter(
      routes,
      withNavigationErrorHandler((event) => inject(NavigationNote).failed(event)),
      withRouterConfig({ resolveNavigationPromiseOnError: true }),
    ),
    // The shell's texts and the school's name are loaded before the first render, so no key and no
    // empty heading is ever shown. The appearance follows the system's scheme from the start.
    provideAppInitializer(() => {
      const appearance = inject(Appearance);
      const school = inject(School);
      // Who is signed in is asked beside the texts and the school, not after them.
      inject(AuthService).ahead();
      return Promise.all([inject(I18n).register('shell', shellDictionary), school.load()]).then(() =>
        appearance.begin(school.locales(), school.defaultLocale()),
      );
    }),
  ],
};
