import { Address, Phone, PhoneKind } from '../../../gen/schulkern/core/v1/people';
import type { I18nKey } from '../i18n/i18n';

/**
 * A family's address and phone numbers and a student's statistics data (slice 1A.10, UJ-17.S58,
 * S59, E30): the checks the server makes (internal/core/people/contact.go), so the form names a
 * problem next to its field before anything is sent, and the way the pages show the values.
 */

/** The kinds of a phone number in the order of the form, with their labels. */
export const PHONE_KINDS: readonly { kind: PhoneKind; key: I18nKey; field: string }[] = [
  { kind: PhoneKind.PHONE_KIND_MOBILE, key: 'people.phone.MOBILE', field: 'MOBILE' },
  { kind: PhoneKind.PHONE_KIND_PRIVATE, key: 'people.phone.PRIVATE', field: 'PRIVATE' },
  { kind: PhoneKind.PHONE_KIND_WORK, key: 'people.phone.WORK', field: 'WORK' },
];

export function phoneKey(kind: PhoneKind): I18nKey {
  return PHONE_KINDS.find((k) => k.kind === kind)?.key ?? 'people.phone.MOBILE';
}

/**
 * A number as people write it in E.164: "079 000 11 22", "0041 79 …" and "+41 79 …" all become
 * "+41790001122"; a national number is Swiss. undefined for anything that is no number.
 */
export function normalizePhone(text: string): string | undefined {
  const trimmed = text.trim();
  if (!/^\+?[0-9 .\-/()]+$/.test(trimmed)) return undefined;
  let n = (trimmed.startsWith('+') ? '+' : '') + trimmed.replace(/[^0-9]/g, '');
  // The international prefix 00 first, then "+41 (0)79 …" and "0041 (0)79 …" lose the national 0.
  if (n.startsWith('00')) n = '+' + n.slice(2);
  n = n.replace(/^\+410/, '+41');
  if (/^0/.test(n)) n = '+41' + n.slice(1);
  else if (!n.startsWith('+')) return undefined;
  if (!/^\+[1-9][0-9]{6,14}$/.test(n)) return undefined;
  if (n.startsWith('+41') && n.length !== 12) return undefined;
  return n;
}

/** "+41 79 000 11 22" for a Swiss number in E.164; any other number as stored. */
export function formatPhone(e164: string): string {
  const m = /^\+41(\d{2})(\d{3})(\d{2})(\d{2})$/.exec(e164);
  return m ? `+41 ${m[1]} ${m[2]} ${m[3]} ${m[4]}` : e164;
}

/** The 13 digits of an AHV number with a valid EAN-13 check digit (756…); undefined otherwise. */
export function normalizeAhv(text: string): string | undefined {
  const trimmed = text.trim();
  if (!/^[0-9. ]+$/.test(trimmed)) return undefined;
  const d = trimmed.replace(/[. ]/g, '');
  if (d.length !== 13 || !d.startsWith('756')) return undefined;
  let sum = 0;
  for (let i = 0; i < 12; i++) sum += Number(d[i]) * (i % 2 ? 3 : 1);
  return (10 - (sum % 10)) % 10 === Number(d[12]) ? d : undefined;
}

/** "756.1234.5678.97". */
export function formatAhv(digits: string): string {
  return digits.length === 13
    ? `${digits.slice(0, 3)}.${digits.slice(3, 7)}.${digits.slice(7, 11)}.${digits.slice(11)}`
    : digits;
}

/** The fields of an address as the form holds them. */
export interface AddressForm {
  street: string;
  buildingNumber: string;
  postalCode: string;
  town: string;
  countryCode: string;
}

export const EMPTY_ADDRESS: AddressForm = { street: '', buildingNumber: '', postalCode: '', town: '', countryCode: '' };

/** The Type S problems of an address, by field: postal code, town and country once any field is set. */
export function addressErrors(a: AddressForm): Partial<Record<keyof AddressForm, I18nKey>> {
  const e: Partial<Record<keyof AddressForm, I18nKey>> = {};
  const any = Object.values(a).some((v) => v.trim() !== '');
  if (!any) return e;
  if (a.street.trim().length > 70) e.street = 'people.error.tooLong';
  if (a.buildingNumber.trim().length > 16) e.buildingNumber = 'people.error.tooLong';
  if (!a.postalCode.trim()) e.postalCode = 'people.error.postalCode';
  else if (a.postalCode.trim().length > 16) e.postalCode = 'people.error.tooLong';
  if (!a.town.trim()) e.town = 'people.error.town';
  else if (a.town.trim().length > 35) e.town = 'people.error.tooLong';
  if (!/^[A-Z]{2}$/.test(a.countryCode)) e.countryCode = 'people.error.country';
  return e;
}

/** The address to send: undefined when the form is empty. */
export function addressOf(a: AddressForm): Address | undefined {
  if (Object.values(a).every((v) => v.trim() === '')) return undefined;
  return {
    street: a.street.trim(),
    buildingNumber: a.buildingNumber.trim(),
    postalCode: a.postalCode.trim(),
    town: a.town.trim(),
    countryCode: a.countryCode,
  };
}

export function addressForm(a: Address | undefined): AddressForm {
  return a
    ? {
        street: a.street,
        buildingNumber: a.buildingNumber,
        postalCode: a.postalCode,
        town: a.town,
        countryCode: a.countryCode,
      }
    : { ...EMPTY_ADDRESS };
}

/** "Seefeldstrasse 42, 8008 Zürich" (the country only when it is not Switzerland). */
export function addressLine(a: Address | undefined, country: (code: string) => string): string {
  if (!a) return '';
  const parts = [`${a.street} ${a.buildingNumber}`.trim(), `${a.postalCode} ${a.town}`.trim()].filter((p) => p !== '');
  if (a.countryCode && a.countryCode !== 'CH') parts.push(country(a.countryCode));
  return parts.join(', ');
}

/** The phones to send: one per kind that has a number. */
export function phonesOf(numbers: Readonly<Record<string, string>>): Phone[] {
  return PHONE_KINDS.filter((k) => (numbers[k.field] ?? '').trim() !== '').map((k) => ({
    kind: k.kind,
    number: numbers[k.field]!.trim(),
  }));
}

// ISO 3166-1 alpha-2: the countries a nationality or an address may name.
const COUNTRY_CODES =
  'AD,AE,AF,AG,AI,AL,AM,AO,AQ,AR,AS,AT,AU,AW,AX,AZ,BA,BB,BD,BE,BF,BG,BH,BI,BJ,BL,BM,BN,BO,BQ,BR,BS,BT,BV,BW,BY,BZ,CA,CC,CD,CF,CG,CH,CI,CK,CL,CM,CN,CO,CR,CU,CV,CW,CX,CY,CZ,DE,DJ,DK,DM,DO,DZ,EC,EE,EG,EH,ER,ES,ET,FI,FJ,FK,FM,FO,FR,GA,GB,GD,GE,GF,GG,GH,GI,GL,GM,GN,GP,GQ,GR,GS,GT,GU,GW,GY,HK,HM,HN,HR,HT,HU,ID,IE,IL,IM,IN,IO,IQ,IR,IS,IT,JE,JM,JO,JP,KE,KG,KH,KI,KM,KN,KP,KR,KW,KY,KZ,LA,LB,LC,LI,LK,LR,LS,LT,LU,LV,LY,MA,MC,MD,ME,MF,MG,MH,MK,ML,MM,MN,MO,MP,MQ,MR,MS,MT,MU,MV,MW,MX,MY,MZ,NA,NC,NE,NF,NG,NI,NL,NO,NP,NR,NU,NZ,OM,PA,PE,PF,PG,PH,PK,PL,PM,PN,PR,PS,PT,PW,PY,QA,RE,RO,RS,RU,RW,SA,SB,SC,SD,SE,SG,SH,SI,SJ,SK,SL,SM,SN,SO,SR,SS,ST,SV,SX,SY,SZ,TC,TD,TF,TG,TH,TJ,TK,TL,TM,TN,TO,TR,TT,TV,TW,TZ,UA,UG,UM,US,UY,UZ,VA,VC,VE,VG,VI,VN,VU,WF,WS,XK,YE,YT,ZA,ZM,ZW'.split(
    ',',
  );
// ISO 639-1: the first languages.
const LANGUAGE_CODES =
  'aa,ab,af,ak,am,ar,as,ay,az,ba,be,bg,bi,bm,bn,bo,br,bs,ca,ce,co,cs,cy,da,de,dv,dz,ee,el,en,eo,es,et,eu,fa,ff,fi,fj,fo,fr,fy,ga,gd,gl,gn,gu,gv,ha,he,hi,hr,ht,hu,hy,ia,id,ig,ii,is,it,iu,ja,jv,ka,kg,ki,kk,kl,km,kn,ko,ks,ku,kw,ky,la,lb,lg,ln,lo,lt,lu,lv,mg,mh,mi,mk,ml,mn,mr,ms,mt,my,na,nb,nd,ne,nl,nn,no,nr,ny,oc,om,or,os,pa,pl,ps,pt,qu,rm,rn,ro,ru,rw,sa,sc,sd,se,sg,si,sk,sl,sm,sn,so,sq,sr,ss,st,su,sv,sw,ta,te,tg,th,ti,tk,tl,tn,to,tr,ts,tt,tw,ty,ug,uk,ur,uz,ve,vi,wa,wo,xh,yi,yo,za,zh,zu'.split(
    ',',
  );

/** The choices of a select: code and name, sorted by name in the reader's language. */
export interface Choice {
  code: string;
  name: string;
}

/** The first choices of a select: the country and the languages of Switzerland. */
const FIRST_COUNTRIES = ['CH'];
const FIRST_LANGUAGES = ['de', 'fr', 'it', 'rm'];

function choices(codes: readonly string[], first: readonly string[], name: (code: string) => string, locale: string) {
  const all = codes.map((code) => ({ code, name: name(code) }));
  const head = first.map((code) => all.find((c) => c.code === code)!);
  const rest = all.filter((c) => !first.includes(c.code)).sort((a, b) => a.name.localeCompare(b.name, locale));
  return [...head, ...rest];
}

/** The countries in the reader's language (Intl), Switzerland first. */
export function countries(locale: string): Choice[] {
  return choices(COUNTRY_CODES, FIRST_COUNTRIES, (code) => countryName(code, locale), locale);
}

/** The languages in the reader's language (Intl), the national languages first. */
export function languages(locale: string): Choice[] {
  return choices(LANGUAGE_CODES, FIRST_LANGUAGES, (code) => languageName(code, locale), locale);
}

export function countryName(code: string, locale: string): string {
  if (!code) return '';
  try {
    return new Intl.DisplayNames([locale], { type: 'region' }).of(code) ?? code;
  } catch {
    return code;
  }
}

export function languageName(code: string, locale: string): string {
  if (!code) return '';
  try {
    return new Intl.DisplayNames([locale], { type: 'language' }).of(code) ?? code;
  } catch {
    return code;
  }
}

/** The values of sex and curriculum status with their labels. */
export const SEXES: readonly { code: string; key: I18nKey }[] = [
  { code: 'F', key: 'people.stats.sex.F' },
  { code: 'M', key: 'people.stats.sex.M' },
];

export const CURRICULA: readonly { code: string; key: I18nKey }[] = [
  { code: 'REGULAR', key: 'people.stats.curriculum.REGULAR' },
  { code: 'ADAPTED_GOALS', key: 'people.stats.curriculum.ADAPTED_GOALS' },
];

/** A slug for a file name: "OS 7/8" → "os-7-8". */
export function slug(text: string): string {
  return text
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}
