// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, FileField } from '@data-insights-ai/ui';
import { useState } from 'react';

/** The raster types the server takes for a picture; it checks the bytes. */
const accept = 'image/png,image/jpeg,image/gif,image/webp';

/** What the image's fields say. */
export interface ImageLabels {
  file: string;
  hint: string;
  drop: string;
  choose: string;
  empty: string;
  clear: string;
  wrongType: string;
  tooLarge: string;
  /** The checkbox that removes the stored image. */
  remove: string;
}

interface Mutation<T> {
  mutateAsync: (value: T) => Promise<unknown>;
  isPending: boolean;
  error: Error | null;
  reset: () => void;
}

/** An image's part of a settings section's Edit form (a picture, a logo):
 * a new image, or removing the stored one, saved with Save. `save` does
 * neither when nothing was chosen. */
export function useImageChange({
  id,
  maxBytes,
  stored,
  set,
  remove,
  labels,
}: {
  id: string;
  maxBytes: number;
  /** Whether there is an image to remove. */
  stored: boolean;
  set: Mutation<File>;
  remove: Mutation<undefined>;
  labels: ImageLabels;
}) {
  const [file, setFile] = useState<File | undefined>();
  const [removing, setRemoving] = useState(false);
  const field = (
    <>
      <FileField
        id={id}
        label={labels.file}
        hint={labels.hint}
        file={file}
        accept={accept}
        maxBytes={maxBytes}
        dropLabel={labels.drop}
        chooseLabel={labels.choose}
        emptyLabel={labels.empty}
        clearLabel={labels.clear}
        wrongTypeLabel={labels.wrongType}
        tooLargeLabel={labels.tooLarge}
        onFileChange={(next) => {
          setFile(next);
          if (next) setRemoving(false);
        }}
      />
      {stored && !file && (
        <Checkbox
          id={`${id}-remove`}
          checked={removing}
          onChange={(event) => {
            setRemoving(event.target.checked);
          }}
          label={labels.remove}
        />
      )}
    </>
  );
  return {
    field,
    pending: set.isPending || remove.isPending,
    error: set.error ?? remove.error,
    reset: () => {
      setFile(undefined);
      setRemoving(false);
      set.reset();
      remove.reset();
    },
    save: async () => {
      if (file) await set.mutateAsync(file);
      else if (removing) await remove.mutateAsync(undefined);
    },
  };
}
