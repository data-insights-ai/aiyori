// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation } from '@tanstack/react-query';

import { Explained, ProblemError } from '../../../api/problem';

/** A refused change in words: members have to choose a text first, others
 * were quicker, or it breaks a rule every device holds it to. */
function inWords(e: unknown) {
  if (!(e instanceof ProblemError)) return e;
  if (e.is('document-unsettled')) return new Explained('documents.standing.held');
  if (e.status === 422) return new Explained('documents.encrypted.notTaken');
  return e.status === 409 ? new Explained('documents.encrypted.changed') : e;
}

/** A change of a sealed document made outside its text: a new title, an
 * earlier version, the choice of a text. */
export const useSealedChange = <A>(change: (to: A) => Promise<void>) =>
  useMutation({
    mutationFn: (to: A) =>
      change(to).catch((e: unknown) => {
        throw inWords(e);
      }),
  });
