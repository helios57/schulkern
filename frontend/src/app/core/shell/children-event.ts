import { ActivatedRoute, Router } from '@angular/router';

/** The type of the live event of a change to a guardian's children (scope of the guardian's own account). */
export const CHILDREN_EVENT = 'schulkern.core.v1.ChildrenChanged';

/**
 * A guardian chose another child on a page that a link may have opened with one (`?student=…&epoch=…`): the address names the child on the
 * screen from now on, so a reload and the way back show her and not the one of the link (issue 432).
 */
export function chosenChild(router: Router, route: ActivatedRoute, studentId: string): void {
  void router.navigate([], {
    relativeTo: route,
    queryParams: { student: studentId, epoch: null },
    queryParamsHandling: 'merge',
    replaceUrl: true,
  });
}
