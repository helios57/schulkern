import { YearReportDate } from '../../../gen/schulkern/learning/v1/year_report_template';
import { numericDate, parseDate } from '../../core/people/labels';

const FIRST = 2000;

function monthName(locale: string, month: number, year: number): string {
  return new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(Date.UTC(year, month - 1, 1)),
  );
}

/** The date of the reports as a person reads it: "09.07.2027", or "Juli 2027" when only the month is written. */
export function datedText(locale: string, dated: YearReportDate | undefined): string {
  const day = dated?.day;
  if (!day) return '';
  return dated.monthOnly ? monthName(locale, day.month, day.year) : numericDate(day);
}

/** The date as it stands in the report, in its language: "9. Juli 2027", "le 1er juillet 2027" (backend yearreport, dateLine). */
export function printedDate(language: string, dated: YearReportDate | undefined): string {
  const day = dated?.day;
  if (!day || dated.monthOnly) return datedText(language, dated);
  const first = ({ 'fr-CH': '1er', 'it-CH': '1°' } as Record<string, string>)[language];
  const number = day.day === 1 && first ? first : `${day.day}${language === 'de-CH' ? '.' : ''}`;
  return `${language === 'fr-CH' ? 'le ' : ''}${number} ${monthName(language, day.month, day.year)}`;
}

/** Reads a day ("9.7.2027") or a month with its year ("7.2027", "Juli 2027"); undefined when it is neither. */
export function parseDated(locale: string, text: string): YearReportDate | undefined {
  const day = parseDate(text);
  if (day) return { day, monthOnly: false };
  const typed = text.trim().toLowerCase().replace(/\s+/g, ' ');
  const year = Number(/\b(\d{4})$/.exec(typed)?.[1]);
  if (!(year >= FIRST)) return undefined;
  const number = Number(/^(\d{1,2})[./ ]\s?\d{4}$/.exec(typed)?.[1]);
  const month = Array.from({ length: 12 }, (_, i) => i + 1).find(
    (m) => m === number || monthName(locale, m, year).toLowerCase() === typed,
  );
  return month ? { day: { year, month, day: 1 }, monthOnly: true } : undefined;
}
