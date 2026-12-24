import { BroadcastTemplate } from '../../../gen/schulkern/safety/v1/templates';
import { checkTemplate, missing, templateDraft } from './template-form';

const storm = BroadcastTemplate.fromPartial({
  id: 't',
  name: 'Sturm',
  version: 2n,
  texts: [{ locale: 'de-CH', title: 'Sturm', body: 'Alle bleiben zu Hause.' }],
});

describe('the form of a prepared message', () => {
  it('has a text per offered language and keeps one in a language the school no longer offers', () => {
    expect(templateDraft(['fr-CH', 'en'], storm).texts).toEqual({
      'fr-CH': { title: '', body: '' },
      en: { title: '', body: '' },
      'de-CH': { title: 'Sturm', body: 'Alle bleiben zu Hause.' },
    });
  });

  it('saves the languages that have a text', () => {
    expect(checkTemplate(templateDraft(['de-CH', 'en'], storm), 'de-CH')).toEqual({
      template: storm,
      errors: { title: {}, body: {} },
    });
    expect(missing(['de-CH', 'en', 'it-CH'], storm.texts)).toEqual(['en', 'it-CH']);
  });

  it('needs the default language and never half a text', () => {
    const d = templateDraft(['de-CH', 'en'], undefined);
    expect(checkTemplate({ ...d, texts: { ...d.texts, en: { title: 'Storm', body: ' ' } } }, 'de-CH')).toEqual({
      errors: {
        name: 'safety.error.name',
        title: { 'de-CH': 'safety.error.title' },
        body: { 'de-CH': 'safety.error.body', en: 'safety.error.body' },
      },
    });
  });
});
