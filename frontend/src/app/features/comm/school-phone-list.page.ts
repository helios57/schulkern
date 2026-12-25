import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import {
  GetPhoneEntriesResponse,
  GetSchoolPhoneListResponse,
  PhoneListPer,
  PhoneListPupil,
} from '../../../gen/schulkern/comm/v1/phone_list';
import { ListKind } from '../../../gen/schulkern/core/v1/lists';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice, oneAtATime } from '../../core/lists/kept-choice';
import { ListsApi } from '../../core/lists/lists.api';
import { PlaceFilter, placeLine, shownChoice } from '../../core/lists/place-filter';
import { value } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { PhoneApi } from './phone.api';
import { PhoneEntries } from './phone-entries';
import { PhoneRows } from './phone-rows';
import { PostTabs } from './post-tabs';

/** A heading of the page with its children. */
interface Group {
  readonly id: string;
  readonly name: string;
  readonly pupils: readonly PhoneListPupil[];
}

/**
 * *Telefonnummern zum Abmachen* for the team (board SchoolPhoneList; REQ-CUST-COMM-019; UJ-04.S64, E53, E61): every list, narrowed by the filter of
 * the school's lists with a choice of its own, by level when several are shown. The office enters numbers for the parents.
 */
@Component({
  selector: 'sk-school-phone-list-page',
  imports: [Button, Field, Icon, Input, PeopleSearch, PhoneEntries, PhoneRows, PlaceFilter, PostTabs],
  templateUrl: './school-phone-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SchoolPhoneListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PhoneApi);
  private readonly lists = inject(ListsApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly search = new ListSearch();
  protected readonly data = signal<GetSchoolPhoneListResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly printing = signal(false);
  protected readonly notPrinted = signal(false);
  protected readonly kept = new KeptChoice((c) => this.lists.choose(ListKind.LIST_KIND_NUMBERS, c));
  /** The child the office enters numbers for, and what she has. */
  protected readonly pupilId = signal('');
  protected readonly entries = signal<GetPhoneEntriesResponse | undefined>(undefined);

  protected readonly choice = computed(() => {
    const d = this.data();
    return shownChoice(this.kept.picked(), d?.head?.sites ?? [], d?.head?.levels ?? [], d?.pupils ?? []);
  });
  /** The children of the site and the level. */
  protected readonly there = computed(() => {
    const { siteId, levelId } = this.choice();
    return (this.data()?.pupils ?? []).filter(
      (p) => (!siteId || p.siteId === siteId) && (!levelId || p.levelId === levelId),
    );
  });
  protected readonly listed = computed(() => this.there().filter((p) => p.numbers.length > 0));
  protected readonly shown = computed(() =>
    this.search.find(this.listed(), (p) => [p.firstName, p.lastName, p.className]),
  );
  protected readonly any = computed(() => this.listed().length > 0);
  private readonly place = computed(() => placeLine(this.i18n, this.choice(), this.data()?.head));
  private readonly count = computed(() => {
    const n = this.shown().length;
    return this.i18n.t(n === 1 ? 'comm.phones.count.one' : 'comm.phones.count.many', { n });
  });
  protected readonly summary = computed(() => [this.count(), this.place()].filter((x) => x).join(' · '));
  protected readonly groups = computed<Group[]>(() => {
    const d = this.data();
    const byClass = d?.per === PhoneListPer.PHONE_LIST_PER_CLASS;
    const levels = d?.head?.levels ?? [];
    const sites = d?.head?.sites ?? [];
    const out = new Map<string, { name: string; order: string; pupils: PhoneListPupil[] }>();
    for (const p of this.shown()) {
      const id = byClass ? `${p.siteId} ${p.className}` : `${p.siteId} ${p.levelId}`;
      const at = levels.findIndex((l) => l.id === p.levelId);
      const name = byClass ? p.className : (levels[at]?.name ?? this.i18n.t('comm.phones.noLevel'));
      const site = sites.length > 1 && !this.choice().siteId ? (sites.find((s) => s.id === p.siteId)?.name ?? '') : '';
      const group = out.get(id) ?? {
        name: [name, site].filter(Boolean).join(' · '),
        order: `${String(at < 0 ? 99 : at).padStart(2, '0')} ${name} ${site}`,
        pupils: [],
      };
      group.pupils.push(p);
      out.set(id, group);
    }
    return [...out]
      .map(([id, g]) => ({ id, ...g }))
      .sort((a, b) => a.order.localeCompare(b.order, undefined, { numeric: true }));
  });

  private readonly load = oneAtATime(async () => {
    try {
      const data = await this.api.school();
      this.data.set(data);
      this.failed.set(false);
      if (data.offered) this.kept.open(data.head?.scope);
    } catch (error) {
      console.warn('the phone lists did not load', error);
      this.failed.set(true);
    }
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.pupilId();
      const call = ++latest;
      if (!id) return this.entries.set(undefined);
      untracked(() =>
        this.api.entries(id).then(
          (e) => {
            if (call === latest) this.entries.set(e);
          },
          (error: unknown) => {
            console.warn('the numbers of the child did not load', error);
            if (call === latest) this.pupilId.set('');
          },
        ),
      );
    });
  }

  protected async pdf(): Promise<void> {
    if (this.printing() || this.shown().length === 0) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    try {
      const { fileName, data } = await this.api.pdf({
        listId: '',
        ...this.choice(),
        search: this.search.printed(this.shown().map((p) => p.studentId)),
      });
      saveFile(this.document, { fileName, data, contentType: 'application/pdf' });
    } catch (error) {
      console.warn('the phone list was not exported', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
