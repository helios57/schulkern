import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of } from 'rxjs';
import { Module, ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n } from '../../../core/i18n/i18n';
import { KindsApi } from '../office/kinds.api';
import { ModuleEditPage } from './module-edit.page';
import { ModulesApi } from './modules.api';
import { modulesDictionary } from './modules.i18n';

const stored = Module.fromPartial({
  id: 'm',
  title: 'Werken',
  kind: ModuleKind.MODULE_KIND_GUIDED,
  workloadTenths: 20,
  description: 'Mit Holz.',
  editable: true,
});

/** The page of /modules/new (id empty) or /modules/:id; `loaded` answers GetModule. */
async function open(id: string) {
  const loaded = new Subject<{ module: Module }>();
  const saved: string[] = [];
  const transport = {
    request: (_service: unknown, method: { name: string }, request: { fields?: { description: string } }) => {
      if (method.name === 'GetModule') return loaded;
      if (method.name !== 'UpdateModule') return of({ modules: [], settings: undefined, types: [] });
      saved.push(request.fields!.description);
      return of({ module: { ...stored, description: request.fields!.description }, warnings: [], affectedStudents: 0 });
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
  const fixture = TestBed.createComponent(ModuleEditPage);
  const host = fixture.nativeElement as HTMLElement;
  return {
    loaded,
    saved,
    find: <T extends HTMLElement>(name: string) => host.querySelector<T>(`[data-e2e="moduleEdit.${name}"]`),
    // A few ticks: an answer passes through the API's own promises.
    settle: async () => {
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();
    },
  };
}

describe('ModuleEditPage', () => {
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

  it('shows the form of a new module at once', async () => {
    const page = await open('');
    await page.settle();
    expect(page.find('description')).not.toBeNull();
  });
});
