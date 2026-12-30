"use client";

import { useCallback, useEffect, useRef, type PointerEvent } from "react";
import { Button } from "@/components/ui/button";
import { NO_DRAWING, PAD_RATIO, paint, toPicture, type Drawing, type Point } from "./ink";

interface Props {
  drawing: Drawing;
  onDraw: (drawing: Drawing) => void;
}

/** The point under the pointer, kept inside the pad. */
function pointAt({ clientX, clientY }: { clientX: number; clientY: number }, pad: DOMRect): Point {
  const within = (value: number, most: number) => Math.max(0, Math.min(value, most));
  return [within((clientX - pad.left) / pad.width, 1), within((clientY - pad.top) / pad.width, PAD_RATIO)];
}

/** A white box to sign in with a mouse, a finger or a pen. */
export function SignaturePad({ drawing, onDraw }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null);
  // The stroke being drawn, and by which pointer: others are ignored.
  const live = useRef<{ pointer: number; stroke: Point[] } | null>(null);
  const { strokes } = drawing;

  const repaint = useCallback(() => {
    const el = canvas.current;
    const ctx = el?.getContext("2d");
    if (!el || !ctx) return;
    const { width, height } = el.getBoundingClientRect();
    const pixels = [Math.round(width * devicePixelRatio), Math.round(height * devicePixelRatio)];
    if (el.width !== pixels[0] || el.height !== pixels[1]) [el.width, el.height] = pixels;
    ctx.clearRect(0, 0, el.width, el.height);
    paint(ctx, live.current ? [...strokes, live.current.stroke] : strokes, el.width, getComputedStyle(el).color);
  }, [strokes]);

  // It reports the size as soon as it watches, so this also paints.
  useEffect(() => {
    const el = canvas.current;
    if (!el) return;
    const observer = new ResizeObserver(repaint);
    observer.observe(el);
    return () => observer.disconnect();
  }, [repaint]);

  const start = (e: PointerEvent<HTMLCanvasElement>) => {
    if (live.current || e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    live.current = { pointer: e.pointerId, stroke: [pointAt(e, e.currentTarget.getBoundingClientRect())] };
    repaint();
  };

  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    if (live.current?.pointer !== e.pointerId) return;
    const { stroke } = live.current;
    const pad = e.currentTarget.getBoundingClientRect();
    // The browser may have gathered several moves into this event.
    const gathered = e.nativeEvent.getCoalescedEvents?.() ?? [];
    for (const step of gathered.length > 0 ? gathered : [e.nativeEvent]) {
      const point = pointAt(step, pad);
      const [x, y] = stroke[stroke.length - 1];
      if (point[0] !== x || point[1] !== y) stroke.push(point);
    }
    repaint();
  };

  const end = (e: PointerEvent<HTMLCanvasElement>) => {
    if (live.current?.pointer !== e.pointerId) return;
    const next = [...strokes, live.current.stroke];
    live.current = null;
    onDraw({ strokes: next, picture: toPicture(next, getComputedStyle(e.currentTarget).color) });
  };

  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted-foreground">Your signature</p>
      <canvas
        ref={canvas}
        role="img"
        aria-label="Signature pad. Draw with a mouse, a finger or a pen."
        onPointerDown={start}
        onPointerMove={move}
        onPointerUp={end}
        onPointerCancel={end}
        onLostPointerCapture={end}
        onContextMenu={(e) => e.preventDefault()}
        className="block w-full cursor-crosshair touch-none rounded-tile bg-paper text-primary-foreground select-none"
        style={{ aspectRatio: `1 / ${PAD_RATIO}` }}
      />
      <Button variant="ghost" size="sm" className="self-end" disabled={strokes.length === 0} onClick={() => onDraw(NO_DRAWING)}>
        Clear
      </Button>
    </div>
  );
}
