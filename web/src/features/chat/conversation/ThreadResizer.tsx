// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuItem } from '@data-insights-ai/ui';
import { MoveHorizontal } from 'lucide-react';
import { type KeyboardEvent, type PointerEvent, type RefObject, useState } from 'react';
import { useTranslation } from 'react-i18next';

const key = 'aiyori.threadWidth';
const fallback = 416;
const min = 320;
/** What the channel keeps beside the thread. */
const channelMin = 480;
const step = 16;

function stored(): number {
  try {
    const value = Number(localStorage.getItem(key));
    return Number.isFinite(value) && value >= min ? value : fallback;
  } catch {
    return fallback;
  }
}

function store(width: number) {
  try {
    localStorage.setItem(key, String(Math.round(width)));
  } catch {
    // Without storage the width lasts until the page reloads.
  }
}

/** Sets the thread's width; `keep` false only shows it (while dragging). */
type SetWidth = (width: number, keep?: boolean) => void;

/**
 * The width of the thread beside the channel, in pixels, kept per device
 * (localStorage), as Mattermost keeps its right-hand side's: absolute, so
 * a wider window gives the channel the room; clamped to what the frame
 * leaves the channel.
 */
export function useThreadWidth(): [number, SetWidth] {
  const [width, setWidth] = useState(stored);
  return [
    width,
    (next, keep = true) => {
      setWidth(next);
      if (keep) store(next);
    },
  ];
}

/** The thread's bounds in the frame, the width shown, and a setter that
 * clamps to them. */
function useBounds(frame: RefObject<HTMLElement | null>, width: number, onWidth: SetWidth) {
  // A frame not laid out yet (or in jsdom) measures 0: the width stands.
  const measured = frame.current?.clientWidth ?? 0;
  const max = Math.max(min, (measured > 0 ? measured : width + channelMin) - channelMin);
  const shown = Math.min(Math.max(width, min), max);
  const set = (next: number, keep?: boolean) => {
    onWidth(Math.min(Math.max(next, min), max), keep);
  };
  return { max, shown, set };
}

interface WidthProps {
  frame: RefObject<HTMLElement | null>;
  width: number;
  onWidth: SetWidth;
}

/**
 * The divider between the channel and its thread: dragging it, or the
 * arrow keys while it has focus (Home and End to the ends), make the
 * thread wider or narrower; a drag is kept when it ends. A WAI-ARIA
 * window splitter; ThreadWidthMenu does the same with single taps.
 */
export function ThreadResizer({
  frame,
  width,
  onWidth,
  controls,
}: WidthProps & { controls: string }) {
  const { t } = useTranslation();
  const { max, shown, set } = useBounds(frame, width, onWidth);
  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    const box = frame.current?.getBoundingClientRect();
    if (!box) return;
    const target = event.currentTarget;
    target.setPointerCapture(event.pointerId);
    let last = shown;
    const move = (e: globalThis.PointerEvent) => {
      last = box.right - e.clientX;
      set(last, false);
    };
    const end = () => {
      target.removeEventListener('pointermove', move);
      target.removeEventListener('pointerup', end);
      target.removeEventListener('pointercancel', end);
      set(last);
    };
    target.addEventListener('pointermove', move);
    target.addEventListener('pointerup', end);
    target.addEventListener('pointercancel', end);
  };
  const keys: Record<string, () => number> = {
    ArrowLeft: () => shown + step,
    ArrowRight: () => shown - step,
    Home: () => min,
    End: () => max,
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const next = keys[event.key];
    if (!next) return;
    event.preventDefault();
    set(next());
  };
  return (
    <div
      className="thread-resizer"
      role="separator"
      aria-orientation="vertical"
      aria-label={t('chat.thread.resize')}
      aria-controls={controls}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={Math.round(shown)}
      tabIndex={0}
      onPointerDown={onPointerDown}
      onKeyDown={onKeyDown}
    />
  );
}

const presets = ['narrow', 'medium', 'wide'] as const;

/** The thread's width in three steps, from its head: what the divider
 * does without dragging (WCAG 2.5.7). */
export function ThreadWidthMenu({ frame, width, onWidth }: WidthProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const { max, shown, set } = useBounds(frame, width, onWidth);
  const widths = { narrow: min, medium: Math.min(fallback, max), wide: max };
  const closest = presets.reduce((a, b) =>
    Math.abs(widths[b] - shown) < Math.abs(widths[a] - shown) ? b : a,
  );
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('chat.thread.width.label')}
      trigger={(props) => (
        <Button
          {...props}
          type="button"
          variant="ghost"
          size="sm"
          iconOnly
          className="thread-width-menu"
          aria-label={t('chat.thread.width.label')}
          title={t('chat.thread.width.label')}
        >
          <MoveHorizontal aria-hidden />
        </Button>
      )}
    >
      {presets.map((p) => (
        <MenuItem
          key={p}
          checked={p === closest}
          onSelect={() => {
            setOpen(false);
            set(widths[p]);
          }}
        >
          {t(`chat.thread.width.${p}`)}
        </MenuItem>
      ))}
    </Menu>
  );
}
