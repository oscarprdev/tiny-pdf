"use client";

import { useId, useState, useTransition, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Dialog, DialogActions } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { useErrorToast } from "@/components/use-error-toast";
import { api, ApiError, type StoredFile } from "@/lib/api";
import { fileKind } from "@/lib/files";
import { closeTab, renameTab } from "@/lib/tabs";
import { dismiss } from "@/lib/toast";

interface Props {
  file: StoredFile;
  onClose: () => void;
}

/** The name without its extension, and the extension, which stays as the file's format. */
function splitName(name: string): [string, string] {
  const ext = /\.[^.]+$/.exec(name)?.[0] ?? "";
  return [ext ? name.slice(0, -ext.length) : name, ext];
}

/** Edit: a new name for the file. Its tab follows it. */
export function RenameDialog({ file, onClose }: Props) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [base, ext] = splitName(file.name);
  const [pending, startTransition] = useTransition();
  const [error, setError] = useState("");
  const report = useErrorToast();
  const inputId = useId();
  const errorId = useId();

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const name = String(new FormData(e.currentTarget).get("name") ?? "").trim();
    if (!name) return setError("Give the file a name.");
    if (name === base) return onClose();
    startTransition(async () => {
      const key = `rename:${file.id}`;
      dismiss(key);
      try {
        const renamed = await store.rename(file.id, name + ext);
        renameTab(file.id, renamed.id);
        refresh();
        onClose();
      } catch (err) {
        report(key, `Couldn’t rename “${file.name}”`, err);
      }
    });
  };

  return (
    <Dialog title="Edit name" onClose={onClose} busy={pending}>
      <form onSubmit={submit} className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <label htmlFor={inputId} className="text-xs text-muted-foreground">
            Name
          </label>
          <div className="relative">
            <Input
              id={inputId}
              name="name"
              defaultValue={base}
              autoComplete="off"
              spellCheck={false}
              maxLength={200}
              onFocus={(e) => e.currentTarget.select()}
              onChange={() => error && setError("")}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? errorId : undefined}
              className={ext ? "pe-16" : undefined}
            />
            {ext && <span className="pointer-events-none absolute end-4 top-1/2 -translate-y-1/2 text-sm text-muted-foreground">{ext}</span>}
          </div>
          {error && (
            <p id={errorId} role="alert" className="text-destructive">
              {error}
            </p>
          )}
        </div>
        <DialogActions>
          <Button variant="ghost" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button type="submit" disabled={pending}>
            {pending && <Spinner />}
            Save
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}

/** Delete: asks first, as there is no way back. Its tab closes with it. */
export function DeleteDialog({ file, onClose }: Props) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [pending, startTransition] = useTransition();
  const report = useErrorToast();

  const confirm = () =>
    startTransition(async () => {
      const key = `delete:${file.id}`;
      dismiss(key);
      try {
        await store.remove(file.id);
        closeTab(file.id);
        refresh();
        onClose();
      } catch (err) {
        report(key, `Couldn’t delete “${file.name}”`, err);
      }
    });

  return (
    <Dialog title={`Delete “${file.name}”?`} onClose={onClose} busy={pending}>
      <p className="text-muted-foreground">
        {fileKind(file.id) === "pdf"
          ? "It’s deleted for good, with its history. Files made from it stay."
          : "It’s deleted for good. The PDF it was made from stays."}
      </p>
      <DialogActions>
        <Button variant="ghost" onClick={onClose} disabled={pending}>
          Cancel
        </Button>
        <Button variant="destructive" onClick={confirm} disabled={pending}>
          {pending && <Spinner />}
          Delete
        </Button>
      </DialogActions>
    </Dialog>
  );
}

/** Save: puts a copy in the bucket under the file's name, after asking. A taken name asks again before replacing. */
export function SaveDialog({ file, onClose }: Props) {
  const [pending, startTransition] = useTransition();
  const [taken, setTaken] = useState(false);
  const [saved, setSaved] = useState(false);
  const report = useErrorToast();
  const word = fileKind(file.id) === "docx";

  const save = () =>
    startTransition(async () => {
      const key = `save:${file.id}`;
      dismiss(key);
      try {
        await api.saveToBucket(file.id, taken);
        setSaved(true);
      } catch (err) {
        if (err instanceof ApiError && err.status === 409) setTaken(true);
        else report(key, `Couldn’t save “${file.name}” to your bucket`, err);
      }
    });

  if (saved) {
    return (
      <Dialog title="Saved to your bucket" onClose={onClose}>
        <p role="status" className="text-muted-foreground">
          “{file.name}” is in your bucket now, next to your other files.
        </p>
        <DialogActions>
          <Button onClick={onClose}>Done</Button>
        </DialogActions>
      </Dialog>
    );
  }

  return (
    <Dialog title={`Save “${file.name}” to your bucket?`} onClose={onClose} busy={pending}>
      <p className="text-muted-foreground">
        {word ? "A Word copy" : "A copy"} goes to the top of your bucket as “{file.name}”. The file here stays as it is.
      </p>
      {taken && <p role="alert">“{file.name}” is already in your bucket. Replace it with this copy?</p>}
      <DialogActions>
        <Button variant="ghost" onClick={onClose} disabled={pending}>
          Cancel
        </Button>
        <Button onClick={save} disabled={pending}>
          {pending && <Spinner />}
          {taken ? "Replace" : "Save"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
