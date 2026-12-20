import { component$, useSignal, useTask$, type QRL } from "@builder.io/qwik";

interface Props {
  open: boolean;
  title: string;
  message: string;
  confirmLabel: string;
  danger: boolean; // the confirm button is red: the action destroys something
  onConfirm$: QRL<() => void>;
  onCancel$: QRL<() => void>; // cancel button, Escape, or a click outside
}

/**
 * A modal confirmation, built on the native <dialog>: the browser traps the
 * focus inside, closes it on Escape and dims the page behind it. Cancel has
 * the focus when it opens, so Enter never confirms by accident.
 */
export const ConfirmDialog = component$<Props>((props) => {
  const dialog = useSignal<HTMLDialogElement>();

  // Open and close the dialog as `open` changes.
  useTask$(({ track }) => {
    const open = track(() => props.open);
    const el = dialog.value;
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  });

  return (
    <dialog
      ref={dialog}
      class="dialog"
      aria-labelledby="dialog-title"
      aria-describedby="dialog-message"
      onClose$={() => props.onCancel$()}
      onClick$={(e, el) => e.target === el && props.onCancel$()}
    >
      <div class="dialog-body">
        <h2 id="dialog-title">{props.title}</h2>
        <p id="dialog-message">{props.message}</p>
      </div>
      <div class="dialog-actions">
        <button class="button ghost" onClick$={() => props.onCancel$()}>
          Cancel
        </button>
        <button class={["button", props.danger ? "danger" : "primary"]} onClick$={() => props.onConfirm$()}>
          {props.confirmLabel}
        </button>
      </div>
    </dialog>
  );
});
