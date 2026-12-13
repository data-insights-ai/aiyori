// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import type { CSSProperties, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { Markdown } from '../markdown';
import './messages.css';

type Card = components['schemas']['MessageCard'];

const tones = ['good', 'warning', 'danger'] as const;
type Tone = (typeof tones)[number];

const isTone = (color: string | undefined): color is Tone => tones.some((tone) => tone === color);

/** The structured blocks a webhook posted under a message's text
 * (Mattermost's and Slack's message attachments): a coloured bar, an
 * author, a linked title, Markdown text and fields, a footer. The API
 * keeps no image of them, so none loads from the sender's host. */
export function MessageCards({ id, cards }: { id: string; cards: Card[] | undefined }) {
  if (!cards?.length) return null;
  return (
    <div className="msg-cards">
      {cards.map((card, i) => (
        <MessageCard key={i} id={`${id}-card-${String(i)}`} card={card} />
      ))}
    </div>
  );
}

function MessageCard({ id, card }: { id: string; card: Card }) {
  const { t } = useTranslation();
  const tone = isTone(card.color) ? card.color : undefined;
  // A hex color is the sender's own; the bar is decoration, no text.
  const style =
    card.color && !tone ? ({ '--msg-card-color': card.color } as CSSProperties) : undefined;
  return (
    <>
      {card.pretext && <Markdown id={`${id}-pretext`} text={card.pretext} />}
      <div className="msg-card" data-tone={tone} style={style}>
        {/* The bar's tone in words too, not by its colour alone (WCAG 1.4.1). */}
        {tone && <span className="sr-only">{t(`chat.cardTone.${tone}`)}</span>}
        {card.authorName && (
          <p className="msg-card-author">{linked(card.authorName, card.authorLink)}</p>
        )}
        {card.title && <p className="msg-card-title">{linked(card.title, card.titleLink)}</p>}
        {card.text && <Markdown id={`${id}-text`} text={card.text} />}
        {card.fields && card.fields.length > 0 && (
          <dl className="msg-card-fields">
            {card.fields.map((f, i) => (
              <div key={i} className={f.short ? 'msg-card-field-short' : undefined}>
                <dt>{f.title ?? ''}</dt>
                <dd>
                  <Markdown id={`${id}-field-${String(i)}`} text={f.value ?? ''} />
                </dd>
              </div>
            ))}
          </dl>
        )}
        {card.footer && <p className="msg-card-footer">{card.footer}</p>}
      </div>
    </>
  );
}

/** A text, as a link that opens apart when the card gives one. */
function linked(text: string, href: string | undefined): ReactNode {
  if (!href) return text;
  return (
    <TextLink href={href} target="_blank" rel="noopener noreferrer nofollow">
      {text}
    </TextLink>
  );
}
