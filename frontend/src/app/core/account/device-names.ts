import { I18n, I18nKey } from '../i18n/i18n';

/** The device names of the session list, by the server's codes (AccountSession.device). */
const DEVICES: Readonly<Record<string, I18nKey>> = {
  IPHONE: 'account.device.IPHONE',
  IPAD: 'account.device.IPAD',
  ANDROID_PHONE: 'account.device.ANDROID_PHONE',
  ANDROID_TABLET: 'account.device.ANDROID_TABLET',
  MAC: 'account.device.MAC',
  WINDOWS: 'account.device.WINDOWS',
  LINUX: 'account.device.LINUX',
};

/** The browser families, by the server's codes (AccountSession.browser). */
const BROWSERS: Readonly<Record<string, I18nKey>> = {
  SAFARI: 'account.browser.SAFARI',
  CHROME: 'account.browser.CHROME',
  FIREFOX: 'account.browser.FIREFOX',
  EDGE: 'account.browser.EDGE',
};

/** The kind of device a session or a pairing was opened on. */
export function deviceName(i18n: Pick<I18n, 't'>, code: string): string {
  return i18n.t(DEVICES[code] ?? 'account.device.unknown');
}

/** The browser family of a session or a pairing. */
export function browserName(i18n: Pick<I18n, 't'>, code: string): string {
  return i18n.t(BROWSERS[code] ?? 'account.browser.unknown');
}
