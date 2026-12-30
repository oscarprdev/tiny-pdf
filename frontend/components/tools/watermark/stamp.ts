// What a watermark is made of before it is sent: text the standard PDF font can
// write goes as text, any other text as a picture the browser draws.

/** Characters, as the backend counts them. */
export const MAX_TEXT = 100;

/** The backend takes pictures up to this size. */
const MAX_PICTURE_BYTES = 2 * 1024 * 1024;

/** The gray of a text watermark, the same the backend writes text in. */
const STAMP_GRAY = "#808080";

/** What WinAnsiEncoding has beyond ASCII and Latin-1. */
const WIN_ANSI_EXTRA = "€‚ƒ„…†‡ˆ‰Š‹ŒŽ‘’“”•–—˜™š›œžŸ";

/** The text as it is sent: composed, on one line, without spaces around it. */
export const cleanText = (text: string) => text.normalize("NFC").replace(/\p{Cc}/gu, " ").trim();

/** Whether the standard PDF font (Helvetica, WinAnsiEncoding) can write all of the text. */
export const isWritable = (text: string) =>
  [...text].every((char) => {
    const code = char.codePointAt(0) ?? 0;
    return (code >= 0x20 && code < 0x7f) || (code >= 0xa0 && code <= 0xff) || WIN_ANSI_EXTRA.includes(char);
  });

/** Why a chosen file can't be used, if it can't. The backend checks its content. */
export function pictureProblem(file: File): string | null {
  if (file.type !== "image/png" && file.type !== "image/jpeg") return "Choose a PNG or JPEG picture.";
  if (file.size > MAX_PICTURE_BYTES) return "This picture is larger than 2 MB. Choose a smaller one.";
  return null;
}

// The picture of a text stays well within what the backend takes: 4096 pixels a
// side and 4 megapixels.
const FONT_SIZE = 200;
const MAX_WIDTH = 4000;
const MAX_HEIGHT = 1000;
const PADDING = 2; // for the soft edges of the letters

/** Draws the text on a transparent PNG, with the fonts and the shaping of the browser. */
export async function textPicture(text: string): Promise<Blob> {
  const canvas = document.createElement("canvas");
  const context = canvas.getContext("2d");
  if (!context) throw new Error("This browser can’t draw the text. Try a picture instead.");
  const rightToLeft = /^[^\p{L}]*[\p{Script=Arabic}\p{Script=Hebrew}]/u.test(text);

  // Resizing a canvas resets its context, so this is applied again after it.
  const measure = (size: number) => {
    context.font = `${size}px Helvetica, Arial, sans-serif`;
    context.direction = rightToLeft ? "rtl" : "ltr";
    context.textAlign = "left";
    const box = context.measureText(text);
    return {
      left: box.actualBoundingBoxLeft,
      ascent: box.actualBoundingBoxAscent,
      width: box.actualBoundingBoxLeft + box.actualBoundingBoxRight,
      height: box.actualBoundingBoxAscent + box.actualBoundingBoxDescent,
    };
  };
  const full = measure(FONT_SIZE);
  if (!(full.width > 0 && full.height > 0)) throw new Error("This text has nothing to show. Write something else.");
  const size = FONT_SIZE * Math.min(1, MAX_WIDTH / full.width, MAX_HEIGHT / full.height);
  const box = measure(size);
  canvas.width = Math.ceil(box.width) + 2 * PADDING;
  canvas.height = Math.ceil(box.height) + 2 * PADDING;
  measure(size);
  context.fillStyle = STAMP_GRAY;
  context.fillText(text, box.left + PADDING, box.ascent + PADDING);

  const picture = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
  if (!picture || picture.size > MAX_PICTURE_BYTES) throw new Error("This text can’t be drawn. Try a shorter one.");
  return picture;
}

/** How a picture goes in the options of the tool. */
export const base64 = (data: Blob) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",")[1] ?? "");
    reader.onerror = () => reject(new Error("The picture couldn’t be read. Choose it again."));
    reader.readAsDataURL(data);
  });
