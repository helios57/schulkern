import { Signal, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute } from '@angular/router';
import { map } from 'rxjs';

/** A parameter of the route as a signal, so a page follows a link to another report. */
export function routeParam(name: string): Signal<string> {
  return toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get(name) ?? '')), { requireSync: true });
}

/** A parameter of the address after "?", empty without one. */
export function queryParam(name: string): Signal<string> {
  return toSignal(inject(ActivatedRoute).queryParamMap.pipe(map((p) => p.get(name) ?? '')), { requireSync: true });
}
