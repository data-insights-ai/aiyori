// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { Bot } from 'lucide-react';
import type { ReactNode } from 'react';

/** An AI tool asking the person to decide (a proposed message, reading
 * for them) at the top of the page: a region named by its title, the
 * tool's text in the body, the answers as actions. */
export function ToolNotice({
  title,
  children,
  actions,
}: {
  title: string;
  children: ReactNode;
  actions: ReactNode;
}) {
  return (
    <section aria-label={title}>
      <Notice tone="neutral">
        <NoticeIcon>
          <Bot />
        </NoticeIcon>
        <NoticeText>
          <NoticeTitle>{title}</NoticeTitle>
          <NoticeBody>{children}</NoticeBody>
        </NoticeText>
        <NoticeAction>{actions}</NoticeAction>
      </Notice>
    </section>
  );
}
