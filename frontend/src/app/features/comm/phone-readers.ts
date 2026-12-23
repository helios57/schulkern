import { PhoneEntryChild, PhoneListPer } from '../../../gen/schulkern/comm/v1/phone_list';
import { I18n, I18nKey } from '../../core/i18n/i18n';

/** Whom the list is for, as the text before a release says it: the level or the class, with the site when there are several. */
export function readersText(i18n: I18n, child: PhoneEntryChild, per: PhoneListPer): string {
  const byClass = per === PhoneListPer.PHONE_LIST_PER_CLASS;
  const key: I18nKey = child.site
    ? byClass
      ? 'comm.phones.readers.classSite'
      : 'comm.phones.readers.levelSite'
    : byClass
      ? 'comm.phones.readers.class'
      : 'comm.phones.readers.level';
  return i18n.t(key, { group: child.group || i18n.t('comm.phones.noLevel'), site: child.site });
}
