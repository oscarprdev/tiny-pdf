import type { ReactNode } from "react";
import { Providers } from "../providers";

/** The app itself: behind the sign-in gate and inside the shell. */
export default function Layout({ children }: { children: ReactNode }) {
  return <Providers>{children}</Providers>;
}
