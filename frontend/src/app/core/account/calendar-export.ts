import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, signal } from '@angular/core';
import { CalendarFeed, CalendarKind } from '../../../gen/schulkern/account/v1/calendar';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { zurichDay } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { accountDictionary } from './account.i18n';
import { CalendarApi } from './calendar.api';
import { isDemoRefusal } from './notification-choice';

/** The id of a section's heading per kind, so the three boards can have several sections on one page. */
const KIND_NAME: Readonly<Record<number, string>> = {
  [CalendarKind.CALENDAR_KIND_STUDENT]: 'student',
  [CalendarKind.CALENDAR_KIND_FAMILY]: 'family',
  [CalendarKind.CALENDAR_KIND_TEACHER]: 'teacher',
};

/**
 * *Kalender exportieren* (slice 2E.2; REQ-CUST-COMM-009; boards MyWeek, TeacherWeek, Account; UJ-15.S18, S19, UJ-16.S14,
 * UJ-11.S11): the one-time `.ics` file and the subscription link of one calendar of the person. The link is shown only
 * when it is created or renewed ("Wir zeigen ihn nur jetzt an"); later the section says since when it is active. A person
 * without that calendar sees nothing.
 */
@Component({
  selector: 'sk-calendar-export',
  imports: [Button, Icon],
  templateUrl: './calendar-export.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CalendarExport implements OnInit {
  /** The calendar the section is about. */
  readonly kind = input.required<CalendarKind>();
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CalendarApi);
  private readonly document = inject(DOCUMENT);

  protected readonly ready = signal(false);
  protected readonly feed = signal<CalendarFeed | undefined>(undefined);
  /** The URL of the link, kept only until the person leaves the page: it is never returned again. */
  protected readonly link = signal('');
  protected readonly status = signal('');
  protected readonly failed = signal(false);
  /** A demo visitor asked for a link: the visitors share the persona's account, so there is none (REQ-TECH-QA-012). */
  protected readonly demo = signal(false);
  protected readonly busy = signal(false);

  protected readonly name = computed(() => KIND_NAME[this.kind()] ?? 'student');
  /** The lead text of the kind; the family's names its children. */
  protected readonly text = computed(() => {
    const feed = this.feed();
    if (this.kind() === CalendarKind.CALENDAR_KIND_FAMILY) {
      const names = new Intl.ListFormat(this.i18n.locale(), { style: 'long', type: 'conjunction' }).format(
        feed?.children ?? [],
      );
      return this.i18n.t('account.calendar.text.family', { names });
    }
    return this.i18n.t(
      this.kind() === CalendarKind.CALENDAR_KIND_TEACHER
        ? 'account.calendar.text.teacher'
        : 'account.calendar.text.student',
    );
  });
  protected readonly since = computed(() => {
    const at = this.feed()?.since;
    return at ? zurichDay(at.toISOString()) : '';
  });

  ngOnInit(): void {
    void this.load();
  }

  private async load(): Promise<void> {
    await this.i18n.register('account', accountDictionary);
    try {
      this.feed.set((await this.api.list()).find((f) => f.kind === this.kind()));
    } catch {
      this.failed.set(true);
    }
    this.ready.set(true);
  }

  protected async download(): Promise<void> {
    await this.run(async () => {
      const file = await this.api.file(this.kind());
      const url = URL.createObjectURL(new Blob([file.data.slice()], { type: file.contentType }));
      const a = this.document.createElement('a');
      a.href = url;
      a.download = file.fileName;
      a.click();
      URL.revokeObjectURL(url);
      this.status.set('');
    });
  }

  protected async subscribe(): Promise<void> {
    await this.run(async () => this.shown(await this.api.create(this.kind()), 'account.calendar.created'));
  }

  protected async renew(): Promise<void> {
    await this.run(async () => this.shown(await this.api.renew(this.kind()), 'account.calendar.renewed'));
  }

  protected async copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.link());
      this.status.set(this.i18n.t('account.calendar.copied'));
    } catch {
      this.status.set(this.i18n.t('account.calendar.copy.failed'));
    }
  }

  private shown(
    answer: { feed: CalendarFeed; path: string },
    message: 'account.calendar.created' | 'account.calendar.renewed',
  ): void {
    this.feed.set(answer.feed);
    this.link.set(this.document.location.origin + answer.path);
    this.status.set(this.i18n.t(message));
  }

  /** Runs a call with the buttons off; a failure shows the one message of the section, a demo refusal says why. */
  private async run(call: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.failed.set(false);
    this.demo.set(false);
    try {
      await call();
    } catch (error) {
      if (isDemoRefusal(error)) this.demo.set(true);
      else this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
