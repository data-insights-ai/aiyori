// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextField, Toolbar } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import './format.css';

/** What the form starts with where there is no link. */
export const emptyAddress = 'https://';

/** An address as meant: `example.org` is a page, `ada@example.org` a mail. */
export function completed(typed: string): string {
  if (typed === '' || typed === emptyAddress) return '';
  if (/^(mailto:|tel:|[/#])/i.test(typed)) return typed;
  // `localhost:3000` is a host with its port, not a scheme.
  if (/^[a-z][a-z0-9+.-]*:(?!\d)/i.test(typed)) return typed;
  return /^[^\s/@]+@[^\s/@]+$/.test(typed) ? `mailto:${typed}` : `${emptyAddress}${typed}`;
}

/** What a message takes: a page of Aiyori, or any whole address. */
const anyAddress = (href: string) => /^[/#]/.test(href) || URL.canParse(href);

/**
 * The format bar's link form: the address of the link at the selection,
 * which it opens with when there is one. Saving links the selected text,
 * or writes the address as a link where nothing is selected; an empty
 * address removes the link. An address without `https://` gets it; one
 * that is none (`allowed`) is said and nothing is written. Enter saves and Escape closes, and the text
 * gets the focus back. The form is a group in the composer's form (forms
 * do not nest).
 */
export function LinkForm({
  editor,
  address,
  allowed = anyAddress,
  onChange,
  onClose,
}: {
  editor: Editor;
  address: string;
  /** Which addresses the text takes. */
  allowed?: ((href: string) => boolean) | undefined;
  onChange: (address: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [refused, setRefused] = useState(false);
  useEffect(() => {
    // The bar shows for the form also without a selection (Mod+K); once
    // it is in the page, the address takes the focus.
    editor.view.dispatch(editor.state.tr.setMeta('formatBubble', 'show'));
    document.getElementById(`${id}-address`)?.focus();
  }, [editor, id]);
  const close = () => {
    onClose();
    editor.commands.focus();
  };
  const save = () => {
    const href = completed(address.trim());
    if (href !== '' && !allowed(href)) {
      setRefused(true);
      document.getElementById(`${id}-address`)?.focus();
      return;
    }
    const chain = editor.chain().focus().extendMarkRange('link');
    if (href === '') chain.unsetLink().run();
    else if (editor.state.selection.empty && !editor.isActive('link'))
      chain
        .insertContent({ type: 'text', text: href, marks: [{ type: 'link', attrs: { href } }] })
        .run();
    else chain.setLink({ href }).run();
    onClose();
  };
  return (
    <div role="group" aria-label={t('chat.format.link')} className="format-link">
      <TextField
        id={`${id}-address`}
        label={t('chat.format.linkAddress')}
        type="url"
        value={address}
        {...(refused && { hint: t('chat.format.linkInvalid'), hintTone: 'error' as const })}
        onChange={(event) => {
          setRefused(false);
          onChange(event.target.value);
        }}
        onKeyDown={(event) => {
          if (event.key === 'Enter') {
            event.preventDefault();
            save();
          }
          if (event.key === 'Escape') {
            event.preventDefault();
            close();
          }
        }}
      />
      <Toolbar align="end">
        <Button type="button" variant="secondary" size="sm" onClick={close}>
          {t('chat.message.cancel')}
        </Button>
        <Button type="button" size="sm" onClick={save}>
          {t('chat.format.linkSave')}
        </Button>
      </Toolbar>
    </div>
  );
}
