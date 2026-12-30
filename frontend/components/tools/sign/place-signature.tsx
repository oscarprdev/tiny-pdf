"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { useCallback, useId, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { useSession } from "@/components/auth/session";
import { PicturesNotice } from "@/components/pictures-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { Page } from "@/lib/api";
import { usePictures } from "@/lib/use-pictures";
import type { Picture } from "./ink";
import { clamp, widthRange, type Placement } from "./placement";

interface Props {
  sheet: Page;
  number: number; // of this page, from 1
  count: number;
  onPage: (page: number) => void;
  picture: Picture | null;
  ratio: number | null; // of the stamp on this page, see heightRatio
  placement: Placement | null; // already inside the page
  onMove: (placement: Placement) => void;
  onSize: (placement: Placement) => void;
}

const ARROWS: Record<string, readonly [number, number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

/** The chosen page, small, with the signature on it to move and size. */
export function PlaceSignature({ sheet, number, count, onPage, picture, ratio, placement, onMove, onSize }: Props) {
  const { store } = useSession();
  const root = useRef<HTMLDivElement>(null);
  const { failure, retry } = usePictures(root, store.picture);
  const [typed, setTyped] = useState<string | null>(null); // the page number while it is typed
  const drag = useRef<{ pointer: number; x: number; y: number; from: Placement } | null>(null);
  const pageId = useId();
  const sizeId = useId();
  const helpId = useId();

  const draw = useCallback(
    (el: HTMLDivElement | null) => {
      // The backend draws the page and escapes its text, so this is its own markup.
      if (el) el.innerHTML = sheet.svg;
    },
    [sheet.svg],
  );

  const turn = (to: number) => {
    onPage(to);
    retry(); // looks for the pictures of the new page
  };

  const moveBy = (from: Placement, dx: number, dy: number) => {
    if (ratio !== null) onMove(clamp({ ...from, x: from.x + dx, y: from.y + dy }, ratio));
  };

  const grab = (e: PointerEvent<HTMLDivElement>) => {
    if (drag.current || e.button !== 0 || !placement) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = { pointer: e.pointerId, x: e.clientX, y: e.clientY, from: placement };
  };

  const pull = (e: PointerEvent<HTMLDivElement>) => {
    const held = drag.current;
    if (held?.pointer !== e.pointerId || !root.current) return;
    const page = root.current.getBoundingClientRect();
    moveBy(held.from, (e.clientX - held.x) / page.width, (e.clientY - held.y) / page.height);
  };

  const release = (e: PointerEvent<HTMLDivElement>) => {
    if (drag.current?.pointer === e.pointerId) drag.current = null;
  };

  const nudge = (e: KeyboardEvent) => {
    const arrow = ARROWS[e.key];
    if (!arrow || !placement) return;
    e.preventDefault();
    const step = e.shiftKey ? 0.05 : 0.01;
    moveBy(placement, arrow[0] * step, arrow[1] * step);
  };

  const [narrowest, widest] = ratio === null ? [0, 1] : widthRange(ratio);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <Button variant="ghost" size="icon-sm" aria-label="Previous page" disabled={number <= 1} onClick={() => turn(number - 1)}>
          <ChevronLeft aria-hidden="true" className="rtl:rotate-180" />
        </Button>
        <div className="flex items-center gap-2 text-muted-foreground tabular-nums">
          <label htmlFor={pageId}>Page</label>
          <Input
            id={pageId}
            type="number"
            min={1}
            max={count}
            value={typed ?? String(number)}
            onChange={(e) => {
              setTyped(e.target.value);
              const to = Number(e.target.value);
              if (Number.isInteger(to) && to >= 1 && to <= count) turn(to);
            }}
            onBlur={() => setTyped(null)}
            onKeyDown={(e) => e.key === "Enter" && e.preventDefault()} // it isn't what signs
            className="w-20 text-center text-foreground"
          />
          <span>of {count}</span>
        </div>
        <Button variant="ghost" size="icon-sm" aria-label="Next page" disabled={number >= count} onClick={() => turn(number + 1)}>
          <ChevronRight aria-hidden="true" className="rtl:rotate-180" />
        </Button>
      </div>

      <PicturesNotice failure={failure} onRetry={retry} />

      {/* As wide as the panel, but no taller than 24rem. */}
      <div
        ref={root}
        role="group"
        aria-label={`Preview of page ${number}`}
        className="relative mx-auto shrink-0 rounded-xs bg-paper"
        style={{ width: `min(100%, ${(24 * sheet.width) / sheet.height}rem)`, aspectRatio: `${sheet.width} / ${sheet.height}` }}
      >
        <div ref={draw} aria-hidden="true" className="pdf-page pointer-events-none absolute inset-0 select-none" />
        {picture && placement && ratio !== null && (
          <div
            tabIndex={0}
            role="application"
            aria-label={`Signature on page ${number}`}
            aria-describedby={helpId}
            onPointerDown={grab}
            onPointerMove={pull}
            onPointerUp={release}
            onPointerCancel={release}
            onLostPointerCapture={release}
            onKeyDown={nudge}
            className="absolute cursor-move touch-none rounded-xs ring-1 ring-ring outline-none focus-visible:ring-3"
            style={{
              left: `${placement.x * 100}%`,
              top: `${placement.y * 100}%`,
              width: `${placement.width * 100}%`,
              height: `${placement.width * ratio * 100}%`,
            }}
          >
            {/* A data URL made here, so there is nothing to optimize. */}
            <img src={picture.url} alt="" draggable={false} className="size-full select-none" />
          </div>
        )}
      </div>

      {!placement && <p className="text-xs text-muted-foreground">Draw above to place your signature on the page.</p>}
      {placement && (
        <>
          <p id={helpId} className="text-xs text-muted-foreground">
            Drag the signature, or focus it and use the arrow keys. Hold Shift for bigger steps.
          </p>
          <p role="status" className="sr-only">
            {Math.round(placement.x * 100)}% from the left, {Math.round(placement.y * 100)}% from the top
          </p>
          <div className="flex flex-col gap-2">
            <label htmlFor={sizeId} className="text-xs text-muted-foreground">
              Size
            </label>
            <input
              id={sizeId}
              type="range"
              min={narrowest}
              max={widest}
              step="any"
              value={placement.width}
              aria-valuetext={`${Math.round(placement.width * 100)}% of the page width`}
              onChange={(e) => ratio !== null && onSize(clamp({ ...placement, width: Number(e.target.value) }, ratio))}
              className="w-full cursor-pointer rounded-pill accent-primary outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
            />
          </div>
        </>
      )}
    </div>
  );
}
