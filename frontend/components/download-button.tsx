"use client";

import { Download } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useDownload } from "@/components/use-download";

interface Props {
  id: string; // the file to download
  before?: () => Promise<boolean>; // runs first; false calls the download off
  variant?: "primary" | "secondary";
  size?: "default" | "sm";
}

/** Downloads a file. */
export function DownloadButton({ id, before, variant, size }: Props) {
  const { download, pending } = useDownload(id, before);

  return (
    <Button variant={variant} size={size} onClick={download} disabled={pending}>
      {pending ? <Spinner /> : <Download aria-hidden="true" />}
      Download
    </Button>
  );
}
