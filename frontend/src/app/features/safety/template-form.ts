import { BroadcastTemplate } from '../../../gen/schulkern/safety/v1/templates';
import type { I18nKey } from '../../core/i18n/i18n';

export interface TextDraft {
  title: string;
  body: string;
}

/** A prepared message as the form holds it: a title and a text per language the school offers. */
export interface TemplateDraft {
  id: string;
  version: bigint;
  name: string;
  texts: Readonly<Record<string, TextDraft>>;
}

export interface TemplateErrors {
  name?: I18nKey;
  /** By language. */
  title: Readonly<Record<string, I18nKey>>;
  body: Readonly<Record<string, I18nKey>>;
}

/** The draft of a template. A text in a language the school no longer offers stays in it, so a save does not lose it. */
export function templateDraft(locales: readonly string[], t?: BroadcastTemplate): TemplateDraft {
  const texts: Record<string, TextDraft> = {};
  for (const locale of locales) texts[locale] = { title: '', body: '' };
  for (const x of t?.texts ?? []) texts[x.locale] = { title: x.title, body: x.body };
  return { id: t?.id ?? '', version: t?.version ?? 0n, name: t?.name ?? '', texts };
}

const empty = (x: TextDraft) => x.title.trim() === '' && x.body.trim() === '';

/** The template to save, or what is wrong: the default language needs a text, every other one has both parts or none. */
export function checkTemplate(
  d: TemplateDraft,
  defaultLocale: string,
): { template?: BroadcastTemplate; errors: TemplateErrors } {
  const title: Record<string, I18nKey> = {};
  const body: Record<string, I18nKey> = {};
  const errors: TemplateErrors = { title, body };
  if (d.name.trim() === '') errors.name = 'safety.error.name';
  for (const [locale, x] of Object.entries(d.texts)) {
    if (empty(x) && locale !== defaultLocale) continue;
    if (x.title.trim() === '') title[locale] = 'safety.error.title';
    if (x.body.trim() === '') body[locale] = 'safety.error.body';
  }
  if (errors.name || Object.keys(title).length > 0 || Object.keys(body).length > 0) return { errors };
  return {
    errors,
    template: BroadcastTemplate.fromPartial({
      id: d.id,
      version: d.version,
      name: d.name.trim(),
      texts: Object.entries(d.texts)
        .filter(([, x]) => !empty(x))
        .map(([locale, x]) => ({ locale, title: x.title.trim(), body: x.body.trim() })),
    }),
  };
}

/** The offered languages without a text. */
export function missing(locales: readonly string[], texts: readonly { locale: string }[]): string[] {
  return locales.filter((l) => !texts.some((x) => x.locale === l));
}
