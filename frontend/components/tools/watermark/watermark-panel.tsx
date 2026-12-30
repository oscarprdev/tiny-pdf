"use client";

import { Check, FileText, Image as ImageIcon } from "lucide-react";
import Link from "next/link";
import { startTransition, useActionState, useId, useState, type ChangeEvent, type FormEvent } from "react";
import { useSession } from "@/components/auth/session";
import { useRefreshFiles } from "@/components/files-provider";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { errorText, type StoredFile } from "@/lib/api";
import { pdfHref } from "@/lib/files";
import { displayName, formatSize } from "@/lib/format";
import { base64, cleanText, isWritable, MAX_TEXT, pictureProblem, textPicture } from "./stamp";

type Kind = "text" | "image";
type Result = { status: "idle" } | { status: "done"; file: StoredFile } | { status: "error"; message: string };

const KINDS: readonly { id: Kind; label: string }[] = [
  { id: "text", label: "Text" },
  { id: "image", label: "Image" },
];

/** The nine places on a page, row by row. The id is what the backend is asked for. */
const PLACES = [
  { id: "top-left", label: "Top left" },
  { id: "top", label: "Top" },
  { id: "top-right", label: "Top right" },
  { id: "left", label: "Left" },
  { id: "center", label: "Center" },
  { id: "right", label: "Right" },
  { id: "bottom-left", label: "Bottom left" },
  { id: "bottom", label: "Bottom" },
  { id: "bottom-right", label: "Bottom right" },
] as const;

type Place = (typeof PLACES)[number]["id"];

/**
 * Choose a text or a picture and where it goes, and make a copy of the PDF with
 * it on every page. The PDF is never changed.
 */
export function WatermarkPanel({ pdfId }: { pdfId: string }) {
  const refresh = useRefreshFiles();
  const { store } = useSession();
  const [kind, setKind] = useState<Kind>("text");
  const [text, setText] = useState("");
  const [picture, setPicture] = useState<File | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [position, setPosition] = useState<Place>("center");
  const [size, setSize] = useState(50);
  const [opacity, setOpacity] = useState(30);
  const [rotation, setRotation] = useState(45);
  const textId = useId();
  const textHintId = useId();
  const pictureHintId = useId();

  const written = cleanText(text);
  const ready = kind === "text" ? written !== "" : picture !== null;

  const [result, create, pending] = useActionState(async (): Promise<Result> => {
    try {
      let stamp: { text: string } | { image: string };
      if (kind === "image") {
        if (!picture) throw new Error("Choose a picture.");
        stamp = { image: await base64(picture) };
      } else {
        stamp = isWritable(written) ? { text: written } : { image: await base64(await textPicture(written)) };
      }
      const { files } = await store.runTool(pdfId, "watermark", { ...stamp, position, size, opacity, rotation });
      refresh();
      return { status: "done", file: files[0] };
    } catch (e) {
      return { status: "error", message: errorText(e) };
    }
  }, { status: "idle" });

  // Not <form action>: React resets the form after an action, and the controls
  // would no longer show what the state says.
  const submit = (event: FormEvent) => {
    event.preventDefault();
    startTransition(create);
  };

  const choose = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = ""; // so the same file can be chosen again
    if (!file) return;
    const wrong = pictureProblem(file);
    setProblem(wrong);
    setPicture(wrong ? null : file);
  };

  return (
    // The padding keeps focus rings from being cut off where it scrolls.
    <form onSubmit={submit} className="-m-1 flex min-h-0 flex-col gap-6 overflow-y-auto p-1">
      <p className="text-muted-foreground">
        Makes a copy of “{displayName(pdfId)}” with a watermark on every page. The PDF stays as it is.
      </p>

      <fieldset disabled={pending} className="flex min-w-0 flex-col gap-6">
        <fieldset className="flex flex-col">
          <legend className="pb-2 text-xs text-muted-foreground">Watermark</legend>
          <div className="grid grid-cols-2 gap-2">
            {KINDS.map(({ id, label }) => (
              <label
                key={id}
                className="group flex cursor-pointer items-center gap-2 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
              >
                <input type="radio" name="watermark-kind" checked={kind === id} onChange={() => setKind(id)} className="sr-only" />
                <span className="font-medium">{label}</span>
                <Check aria-hidden="true" className="ms-auto size-4 shrink-0 opacity-0 group-has-checked:opacity-100" />
              </label>
            ))}
          </div>
        </fieldset>

        {kind === "text" ? (
          <div className="flex flex-col gap-2">
            <label htmlFor={textId} className="text-xs text-muted-foreground">
              Text
            </label>
            <Input
              id={textId}
              value={text}
              onChange={(e) => setText(e.target.value)}
              maxLength={MAX_TEXT}
              placeholder="Draft"
              autoComplete="off"
              dir="auto"
              aria-describedby={textHintId}
            />
            <p id={textHintId} aria-live="polite" className="text-xs text-muted-foreground">
              {isWritable(written) ? "One line, in gray." : "The standard PDF font can’t write this, so it’s added as a picture."}
            </p>
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            <label className="flex cursor-pointer items-center gap-3 rounded-tile bg-secondary p-3 transition-colors hover:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50">
              <input
                type="file"
                accept="image/png,image/jpeg"
                onChange={choose}
                aria-describedby={pictureHintId}
                className="sr-only"
              />
              <ImageIcon aria-hidden="true" className="size-5 shrink-0" />
              <span className="flex min-w-0 flex-col">
                <span className="truncate font-medium" title={picture?.name}>
                  {picture ? picture.name : "Choose a picture"}
                </span>
                {picture && <span className="text-xs text-muted-foreground tabular-nums">{formatSize(picture.size)}</span>}
              </span>
            </label>
            <p id={pictureHintId} className="text-xs text-muted-foreground">
              PNG or JPEG, up to 2 MB.
            </p>
            {problem && (
              <p role="alert" className="text-destructive">
                {problem}
              </p>
            )}
          </div>
        )}

        <fieldset className="flex flex-col">
          <legend className="pb-2 text-xs text-muted-foreground">Position</legend>
          {/* Left is the left of the page, whatever the direction of the UI. */}
          <div dir="ltr" className="grid w-fit grid-cols-3 gap-1">
            {PLACES.map(({ id, label }) => (
              <label
                key={id}
                title={label}
                className="group flex size-10 cursor-pointer items-center justify-center rounded-icon bg-secondary transition-colors hover:bg-accent has-checked:bg-accent has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
              >
                <input
                  type="radio"
                  name="watermark-position"
                  checked={position === id}
                  onChange={() => setPosition(id)}
                  aria-label={label}
                  className="sr-only"
                />
                <span aria-hidden="true" className="size-1.5 rounded-full bg-muted-foreground group-has-checked:size-3 group-has-checked:bg-foreground" />
              </label>
            ))}
          </div>
        </fieldset>

        <Slider label="Size" hint="Of the page’s width." value={size} unit="%" min={5} max={100} onChange={setSize} />
        <Slider label="Opacity" value={opacity} unit="%" min={5} max={100} onChange={setOpacity} />
        <Slider label="Rotation" value={rotation} unit="°" min={-180} max={180} onChange={setRotation} />
      </fieldset>

      <Button type="submit" disabled={pending || !ready}>
        {pending && <Spinner />}
        {pending ? "Adding…" : "Add watermark"}
      </Button>

      <div role="status" aria-live="polite">
        {result.status === "done" && !pending && <Done file={result.file} />}
      </div>
      {result.status === "error" && !pending && (
        <p role="alert" className="text-destructive">
          {result.message}
        </p>
      )}
    </form>
  );
}

interface SliderProps {
  label: string;
  hint?: string;
  value: number;
  unit: string;
  min: number;
  max: number;
  onChange: (value: number) => void;
}

function Slider({ label, hint, value, unit, min, max, onChange }: SliderProps) {
  const id = useId();
  const hintId = useId();
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-baseline justify-between gap-2 text-xs text-muted-foreground">
        <label htmlFor={id}>{label}</label>
        <span aria-hidden="true" className="tabular-nums">
          {value}
          {unit}
        </span>
      </div>
      <input
        id={id}
        type="range"
        min={min}
        max={max}
        step={5}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
        aria-valuetext={`${value}${unit}`}
        aria-describedby={hint ? hintId : undefined}
        className="h-6 w-full cursor-pointer rounded-pill accent-primary outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
      />
      {hint && (
        <p id={hintId} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  );
}

function Done({ file }: { file: StoredFile }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground">Watermarked PDF created</p>
      <Link
        href={pdfHref(file.id)}
        className="flex min-w-0 items-center gap-3 rounded-tile bg-secondary p-3 outline-none transition-colors hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <FileText aria-hidden="true" className="size-5 shrink-0" />
        <span className="flex min-w-0 flex-col">
          <span className="truncate font-medium" title={file.name}>
            {file.name}
          </span>
          <span className="text-xs text-muted-foreground tabular-nums">{formatSize(file.size)}</span>
        </span>
      </Link>
    </div>
  );
}
