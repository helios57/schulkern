import { ClassListRow } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';
import { BOM, cell } from './audit-text';
import { addressLine, countryName, formatPhone, phoneKey } from './contact';
import { flagKeys, gradeText, numericDate } from './labels';

/**
 * The class list as CSV (UJ-17.S60): UTF-8 with a BOM, separator ";", one row per student in the
 * server's order (by last name): name, birth date, grade, class, coach, and per guardian the name,
 * rights, address, phone numbers and email. It never holds the AHV number or the statistics data:
 * the server does not send them.
 */
export function classListCsv(i18n: Pick<I18n, 't'> & { locale: () => string }, rows: readonly ClassListRow[]): string {
  const guardians = Math.max(1, ...rows.map((r) => r.guardians.length));
  const header: string[] = (
    [
      'people.export.col.lastName',
      'people.export.col.firstName',
      'people.export.col.birthDate',
      'people.export.col.grade',
      'people.export.col.class',
      'people.export.col.coach',
    ] as const satisfies readonly I18nKey[]
  ).map((key) => i18n.t(key));
  for (let n = 1; n <= guardians; n++) {
    for (const key of [
      'people.export.col.guardian',
      'people.export.col.rights',
      'people.export.col.address',
      'people.export.col.phones',
      'people.export.col.email',
    ] as const satisfies readonly I18nKey[])
      header.push(i18n.t(key, { n }));
  }
  const country = (code: string) => countryName(code, i18n.locale());
  const lines = [header.map(cell).join(';')];
  for (const r of rows) {
    const grade = gradeText(r.grade);
    const fields = [
      r.lastName,
      r.firstName,
      numericDate(r.birthDate),
      i18n.t(grade.key, grade.params),
      r.className,
      r.coachName,
    ];
    for (let n = 0; n < guardians; n++) {
      const g = r.guardians[n];
      if (!g) {
        fields.push('', '', '', '', '');
        continue;
      }
      fields.push(
        g.name,
        flagKeys(g.flags)
          .granted.map((key) => i18n.t(key))
          .join(', '),
        addressLine(g.address, country),
        g.phones.map((p) => `${i18n.t(phoneKey(p.kind))} ${formatPhone(p.number)}`).join(', '),
        g.email,
      );
    }
    lines.push(fields.map(cell).join(';'));
  }
  return BOM + lines.join('\r\n') + '\r\n';
}
