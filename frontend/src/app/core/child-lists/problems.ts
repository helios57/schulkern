import { GrpcError, GrpcStatus } from 'nggorpc';
import type { I18nKey } from '../i18n/i18n';

const SAID: Readonly<Record<string, I18nKey>> = {
  title: 'childlists.title.missing',
  full: 'childlists.full',
  empty: 'childlists.none',
  answered: 'childlists.answered',
  late: 'childlists.late',
  unreadable: 'childlists.unreadable',
  value: 'childlists.value.wrong',
  number: 'childlists.value.wrong',
  text: 'childlists.value.wrong',
  option: 'childlists.value.wrong',
};

/** What the page says about a refused command. */
export function problemOf(error: unknown): I18nKey {
  if (!(error instanceof GrpcError)) return 'childlists.failed';
  if (error.code === GrpcStatus.ABORTED) return 'childlists.stale';
  if (error.code === GrpcStatus.ALREADY_EXISTS) return 'childlists.taken';
  if (error.code === GrpcStatus.NOT_FOUND) return 'childlists.gone';
  return SAID[error.message] ?? 'childlists.failed';
}
