// Every tool, in the order the sidebar shows them. A tool is added in the
// tool.ts of its own folder, so this file doesn't change.

import type { Tool } from "@/lib/tools";
import { tool as compress } from "./compress/tool";
import { tool as convert } from "./convert/tool";
import { tool as merge } from "./merge/tool";
import { tool as ocr } from "./ocr/tool";
import { tool as organize } from "./organize/tool";
import { tool as protect } from "./protect/tool";
import { tool as sign } from "./sign/tool";
import { tool as split } from "./split/tool";
import { tool as watermark } from "./watermark/tool";

export const TOOLS: readonly Tool[] = [convert, compress, organize, split, merge, protect, sign, watermark, ocr].filter((t) => t !== null);
