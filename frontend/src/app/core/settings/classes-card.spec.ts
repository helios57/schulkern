import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { NEVER } from 'rxjs';
import { ListClassesResponse, SaveClassResponse } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { EventStream } from '../rpc/events';
import { ClassesCard } from './classes-card';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';

// UJ-17.S73, issue 359: the answer to a save that comes when another class is open already.
describe('the classes: a late answer', () => {
  async function render() {
    let answer!: { resolve: (r: SaveClassResponse) => void; reject: (e: Error) => void };
    const classes = ListClassesResponse.fromPartial({
      classes: [
        { id: 'a', name: 'OS 7/8', classTeacherId: 'simon', coachedByTeacher: 9 },
        { id: 'b', name: 'OS 8/9' },
      ],
      teachers: [
        { id: 'simon', name: 'Simon Hunziker' },
        { id: 'petra', name: 'Petra Lang' },
      ],
    });
    TestBed.configureTestingModule({
      providers: [
        { provide: EventStream, useValue: { of: () => NEVER, snapshots: NEVER } },
        {
          provide: SettingsApi,
          useValue: {
            classes: () => Promise.resolve(classes),
            saveClass: () => new Promise((resolve, reject) => (answer = { resolve, reject })),
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    await i18n.register('people', peopleDictionary);
    const fixture = TestBed.createComponent(ClassesCard);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const click = async (id: string, nth = 0) => {
      all(id)[nth]!.click();
      await fixture.whenStable();
    };
    const settle = async (act: () => void) => {
      act();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      await fixture.whenStable();
    };
    return { all, click, settle, answer: () => answer, name: () => all('settings.class.name')[0] as HTMLInputElement };
  }

  /** The first class is on its way to the server, and the second one is open. */
  async function late() {
    const page = await render();
    await page.click('settings.classes.item.edit');
    await page.click('settings.class.save');
    await page.click('settings.class.cancel');
    await page.click('settings.classes.item.edit', 1);
    expect(page.name().value).toBe('OS 8/9');
    return page;
  }

  it('saved: the other form stays open, and no note scrolls it away', async () => {
    const page = await late();
    await page.settle(() =>
      page.answer().resolve(SaveClassResponse.fromPartial({ class: { id: 'a' }, savedAt: new Date() })),
    );
    expect(page.name()?.value).toBe('OS 8/9');
    expect(page.all('settings.classes.item.saved').map((e) => e.textContent!.trim())).toEqual(['']);
  });

  it('refused: the other form shows nothing of it', async () => {
    const page = await late();
    await page.settle(() => page.answer().reject(new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'class_name_taken')));
    expect(page.name().getAttribute('aria-invalid')).toBeNull();
    expect(page.all('settings.class.failed')).toEqual([]);
  });

  it('says who will be told when another class teacher changes the coach of children', async () => {
    const page = await render();
    const choose = (id: string) =>
      page.settle(() => {
        const field = page.all('settings.class.teacher')[0] as HTMLSelectElement;
        field.value = id;
        field.dispatchEvent(new Event('change'));
      });
    await page.click('settings.classes.item.edit');
    expect(page.all('settings.class.told')).toHaveLength(0);
    await choose('petra');
    expect(page.all('settings.class.told')[0]!.textContent).toContain('Damit wechselt bei 9 Kindern der Coach.');
    expect(page.all('settings.class.told')[0]!.textContent).toContain('Stellvertretung');
    await choose('simon');
    expect(page.all('settings.class.told')).toHaveLength(0);
    // Nobody of this class has the class teacher as a coach.
    await page.click('settings.class.cancel');
    await page.click('settings.classes.item.edit', 1);
    await choose('petra');
    expect(page.all('settings.class.told')).toHaveLength(0);
  });

  it('says it at the class when no other form is open', async () => {
    const page = await render();
    await page.click('settings.classes.item.edit');
    await page.click('settings.class.save');
    await page.settle(() =>
      page
        .answer()
        .resolve(SaveClassResponse.fromPartial({ class: { id: 'a' }, savedAt: new Date('2027-01-11T07:00:00Z') })),
    );
    expect(page.all('settings.classes.item.saved')[0]!.textContent).toContain('Gespeichert um 08:00');
  });
});
