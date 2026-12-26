import { DocumentStatus } from '../../../gen/schulkern/core/v1/documents';
import type { ChipTone } from '../../ui/chip';
import type { IconName } from '../../ui/icon';
import type { I18nKey } from '../i18n/i18n';

/** How a status looks: never colour alone, always an icon and a word. */
export interface StatusLook {
  readonly status: DocumentStatus;
  readonly key: I18nKey;
  readonly tone: ChipTone;
  readonly icon: IconName;
}

/** The statuses in the order of the filter. */
export const STATUSES: readonly StatusLook[] = [
  { status: DocumentStatus.DOCUMENT_STATUS_MISSING, key: 'documents.status.missing', tone: 'warn', icon: 'alert' },
  { status: DocumentStatus.DOCUMENT_STATUS_WAITING, key: 'documents.status.waiting', tone: 'accent', icon: 'clock' },
  { status: DocumentStatus.DOCUMENT_STATUS_FILED, key: 'documents.status.filed', tone: 'ok', icon: 'check' },
  {
    status: DocumentStatus.DOCUMENT_STATUS_NOT_NEEDED,
    key: 'documents.status.notNeeded',
    tone: 'neutral',
    icon: 'minus',
  },
  { status: DocumentStatus.DOCUMENT_STATUS_NONE, key: 'documents.status.none', tone: 'neutral', icon: 'minus' },
];

export const statusLook = (status: DocumentStatus): StatusLook =>
  STATUSES.find((s) => s.status === status) ?? STATUSES[STATUSES.length - 1]!;
