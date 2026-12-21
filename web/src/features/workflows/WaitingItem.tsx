// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import type { ReactNode } from 'react';
import { Workflow } from 'lucide-react';

/** A workflow's item in Waiting for you that is decided elsewhere: its
 * title names the region, and its action leads where it is decided. */
export function WaitingItem({
  title,
  children,
  action,
}: {
  title: string;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <section aria-label={title}>
      <Notice tone="neutral">
        <NoticeIcon>
          <Workflow />
        </NoticeIcon>
        <NoticeText>
          <NoticeTitle>{title}</NoticeTitle>
          <NoticeBody>{children}</NoticeBody>
        </NoticeText>
        {action && <NoticeAction>{action}</NoticeAction>}
      </Notice>
    </section>
  );
}
