import { cn } from "@/lib/utils";
import { Boby } from "./boby";

export function Logo({ className, wordmark = true }: { className?: string; wordmark?: boolean }) {
  return <span className={cn("brand app-wordmark", className)} aria-label="trqsh">
    <Boby width={40} height={34} />
    {wordmark && <span aria-hidden="true">trqsh</span>}
  </span>;
}
