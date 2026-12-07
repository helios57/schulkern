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
import { shellDictionary } from './core/shell/shell.i18n';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideZonelessChangeDetection(),
    provideRouter(routes),
    // The shell's texts are loaded before the first render, so no key is ever shown.
    provideAppInitializer(() => inject(I18n).register('shell', shellDictionary)),
  ],
};
