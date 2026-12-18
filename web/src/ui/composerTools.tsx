// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import {
  type ButtonHTMLAttributes,
  createContext,
  type ReactNode,
  type Ref,
  use,
  useState,
} from 'react';

/** Closes the composer's "+" once a tool did its work, and gives the
 * message field the focus back unless the tool took it (`false`). */
type Done = (focusField?: boolean) => void;

const Sheet = createContext<Done | undefined>(undefined);

/** Around the tools of the composer's "+": they show as labelled rows and
 * close it with `done`. */
export const ToolSheet = Sheet.Provider;

const nothing: Done = () => undefined;

/** What a composer's tool calls once it did its work: close the "+";
 * outside it (the reactions' emoji button), nothing. */
export function useToolDone(): Done {
  return use(Sheet) ?? nothing;
}

/**
 * A composer's tool (attach, send later, …): a row with the icon and the
 * label in the composer's "+", an icon named `label` elsewhere (the
 * reactions' emoji button). It takes a menu's or a panel's trigger props.
 */
export function ToolButton({
  label,
  icon,
  title,
  loading,
  disabled,
  ref,
  className,
  ...rest
}: Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children' | 'aria-label'> & {
  label: string;
  icon: ReactNode;
  loading?: boolean;
  ref?: Ref<HTMLButtonElement>;
}) {
  const inSheet = use(Sheet) !== undefined;
  const common = {
    ...rest,
    ...(ref === undefined ? {} : { ref }),
    type: 'button' as const,
    variant: 'ghost' as const,
  };
  const busy = {
    ...(loading === undefined ? {} : { loading }),
    ...(disabled === undefined ? {} : { disabled }),
  };
  if (inSheet)
    return (
      <Button
        {...common}
        {...busy}
        size="md"
        className={className ? `composer-tool ${className}` : 'composer-tool'}
      >
        {icon}
        <span>{label}</span>
      </Button>
    );
  return (
    <Button
      {...common}
      {...busy}
      size="sm"
      iconOnly
      {...(className ? { className } : {})}
      aria-label={label}
      title={title ?? label}
    >
      {icon}
    </Button>
  );
}

/** A tool in the composer's "+" that opens a dialog (a picker of Drive
 * files or mails, a new poll). The "+" closes once the dialog did its
 * work, so the composer shows on a phone; it renders inside the "+",
 * where its sheet is (useToolDone). */
export function PickerTool({
  label,
  icon,
  picker,
}: {
  label: string;
  icon: ReactNode;
  /** The open dialog: closed without a result, or done after one. */
  picker: (p: { onClose: () => void; onDone: () => void }) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const done = useToolDone();
  return (
    <>
      <ToolButton
        label={label}
        icon={icon}
        onClick={() => {
          setOpen(true);
        }}
      />
      {open &&
        picker({
          onClose: () => {
            setOpen(false);
          },
          onDone: () => {
            setOpen(false);
            done();
          },
        })}
    </>
  );
}
