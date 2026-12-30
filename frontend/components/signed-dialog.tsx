"use client";

import { Button } from "@/components/ui/button";
import { Dialog, DialogActions } from "@/components/ui/dialog";
import { useBreakQuestion } from "@/lib/signed";

/** Asks before a signed PDF is changed, or something is made from it. Mounted once. */
export function SignedDialog() {
  const question = useBreakQuestion();
  if (!question) return null;
  const cancel = () => question.answer(false);
  return (
    <Dialog key={question.id} title="Break the signature?" onClose={cancel}>
      <p className="text-muted-foreground">
        This PDF is digitally signed. The new file won’t carry a valid signature. The original stays as it is.
      </p>
      <DialogActions>
        <Button variant="ghost" onClick={cancel}>
          Cancel
        </Button>
        <Button onClick={() => question.answer(true)}>Make it anyway</Button>
      </DialogActions>
    </Dialog>
  );
}
