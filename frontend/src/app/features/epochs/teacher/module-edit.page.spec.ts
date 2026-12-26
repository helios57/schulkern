import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Navigation, Router, convertToParamMap, provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, map, of } from 'rxjs';
import { Module, ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n } from '../../../core/i18n/i18n';
import { KindsApi } from '../office/kinds.api';
import { ModuleEditPage } from './module-edit.page';
import { ModulesApi } from './modules.api';
import { modulesDictionary } from '../plan/plan.i18n';

const stored = Module.fromPartial({
  id: 'm',
  title: 'Werken',
  kind: ModuleKind.MODULE_KIND_GUIDED,
  workloadTenths: 20,
  description: 'Mit Holz.',
  editable: true,
});

/** The page of /modules/new (id empty) or /modules/:id; `loaded` answers GetModule. */
async function open(id: string, state?: object, subjects?: Subject<unknown>) {
  const loaded = new Subject<{ module: Module }>();
  const saved: string[] = [];
  /** Set, it holds the answers of a save back. */
  const slow: { answers?: Subject<unknown> } = {};
  const transport = {
    request: (_service: unknown, method: { name: string }, request: { fields?: { description: string } }) => {
      if (method.name === 'GetModule') return loaded;
      if (method.name === 'GetSchoolSettings' && subjects) return subjects;
      if (method.name !== 'UpdateModule' && method.name !== 'CreateModule')
        return of({ modules: [], settings: undefined, types: [] });
      saved.push(request.fields!.description);
      const answer = {
        module: { ...stored, description: request.fields!.description },
        warnings: [],
        affectedStudents: 0,
      };
      return slow.answers ? slow.answers.pipe(map(() => answer)) : of(answer);
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      ModulesApi,
      KindsApi,
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap(id ? { id } : {}), queryParamMap: convertToParamMap({}) } },
      },
    ],
  });
  await TestBed.inject(I18n).register('modules', modulesDictionary);
  if (state)
    vi.spyOn(TestBed.inject(Router), 'getCurrentNavigation').mockReturnValue({
      trigger: 'imperative',
      extras: { state },
    } as unknown as Navigation);
  const fixture = TestBed.createComponent(ModuleEditPage);
  const host = fixture.nativeElement as HTMLElement;
  const find = <T extends HTMLElement>(name: string) => host.querySelector<T>(`[data-e2e="moduleEdit.${name}"]`);
  return {
    loaded,
    saved,
    slow,
    type: (name: string, text: string) => {
      const field = find<HTMLInputElement>(name)!;
      field.value = text;
      field.dispatchEvent(new Event('input'));
    },
    find,
    // A few ticks: an answer passes through the API's own promises.
    settle: async () => {
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();
    },
  };
}

describe('ModuleEditPage', () => {
  // UJ-14.E21: what somebody chose is never replaced by the proposal that comes later.
  it('opens the choice of the subject once the subjects are there, and saves nothing before', async () => {
    const subjects = new Subject<unknown>();
    const late = await open('', undefined, subjects);
    await late.settle();
    expect(late.find<HTMLSelectElement>('subject')!.disabled).toBe(true);
    late.type('title', 'Lernatelier');
    late.type('description', 'Ruhig arbeiten.');
    late.find('save')!.click();
    await late.settle();
    expect(late.saved).toEqual([]);
    subjects.next({ settings: { subjects: [{ id: 'de', name: 'Deutsch' }] } });
    subjects.complete();
    await late.settle();
    expect(late.find<HTMLSelectElement>('subject')!.disabled).toBe(false);
    expect(late.saved).toEqual(['Ruhig arbeiten.']);
  });

  it('shows the form of a module once it is loaded, so what is typed is what is saved', async () => {
    const page = await open('m');
    await page.settle();
    expect(page.find('description')).toBeNull();
    expect(page.find('save')).toBeNull();

    page.loaded.next({ module: stored });
    page.loaded.complete();
    await page.settle();
    const description = page.find<HTMLTextAreaElement>('description')!;
    expect(description.value).toBe('Mit Holz.');
    description.value = 'Mit Holz und Leim.';
    description.dispatchEvent(new Event('input'));
    page.find('save')!.click();
    await page.settle();
    expect(page.saved).toEqual(['Mit Holz und Leim.']);
    expect(page.find('status')!.textContent).toContain('Gespeichert');
  });

  it('keeps what is typed while a save runs, does not call it saved, and saves it next', async () => {
    const page = await open('m');
    page.loaded.next({ module: stored });
    page.loaded.complete();
    await page.settle();
    page.slow.answers = new Subject();
    page.type('description', 'Mit Holz und Leim.');
    page.find('save')!.click();
    await page.settle();
    page.type('description', 'Mit Holz und Leim. Schürze mitbringen.');
    page.slow.answers.next(null);
    page.slow.answers.complete();
    await page.settle();
    expect(page.find<HTMLTextAreaElement>('description')!.value).toBe('Mit Holz und Leim. Schürze mitbringen.');
    expect(page.find('status')?.textContent ?? '').not.toContain('Gespeichert');
    page.slow.answers = undefined;
    page.find('save')!.click();
    await page.settle();
    expect(page.saved).toEqual(['Mit Holz und Leim.', 'Mit Holz und Leim. Schürze mitbringen.']);
    expect(page.find('status')!.textContent).toContain('Gespeichert');
  });

  it('takes what is typed while a new module is created along to its page', async () => {
    const page = await open('');
    await page.settle();
    const to = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    page.slow.answers = new Subject();
    page.type('title', 'Werken');
    page.type('description', 'Mit Holz.');
    page.find('save')!.click();
    await page.settle();
    page.type('description', 'Mit Holz und Leim.');
    page.slow.answers.next(null);
    page.slow.answers.complete();
    await page.settle();
    const extras = to.mock.calls[0]![1]!;
    expect(extras.queryParams).toEqual({});
    const typed = extras.state!['typed'];
    expect(typed).toMatchObject({ title: 'Werken', description: 'Mit Holz und Leim.' });

    TestBed.resetTestingModule();
    const next = await open('m', { typed });
    next.loaded.next({ module: stored });
    next.loaded.complete();
    await next.settle();
    expect(next.find<HTMLTextAreaElement>('description')!.value).toBe('Mit Holz und Leim.');
  });

  it('shows the form of a new module at once', async () => {
    const page = await open('');
    await page.settle();
    expect(page.find('description')).not.toBeNull();
  });
});
