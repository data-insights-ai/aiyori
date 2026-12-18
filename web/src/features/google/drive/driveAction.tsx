// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { HardDrive } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { ComposerAction } from '../../slots';
import { useChannel } from '../../chat';
import { useHasDrive } from './driveQueries';
import { driveLinkMarkdown } from './driveLinks';
import { DrivePicker } from './DrivePicker';
import { PickerTool } from '../../../ui/composerTools';

/** Google Drive in the composer, for a person who
 * connected Drive (Settings → Connectors): a tool in its
 * "+" among what adds content, after files, that finds a
 * file and puts its link into the text as one step they can undo; sent,
 * the link shows as the file's card to each reader who can open it. None
 * in an end-to-end encrypted conversation, whose text the server must
 * not read (ADR 0006). */
export const driveAction: ComposerAction = function useDriveAction(context) {
  const { t } = useTranslation();
  const reads = useHasDrive();
  const encrypted = useChannel(context.channelId).data?.encrypted ?? true;
  if (!reads || encrypted) return {};
  const label = t('google.drive.pick');
  return {
    buttonOrder: 15,
    button: () => (
      <PickerTool
        label={label}
        icon={<HardDrive aria-hidden />}
        picker={({ onClose, onDone }) => (
          <DrivePicker
            onClose={onClose}
            onPick={(file) => {
              const text = context.text.trimEnd();
              context.revise(
                `${text}${text === '' ? '' : ' '}${driveLinkMarkdown(file.name, file.link)}`,
              );
              onDone();
            }}
          />
        )}
      />
    ),
  };
};
