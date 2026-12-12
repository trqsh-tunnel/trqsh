import { cn } from "@/lib/utils";

export function Logo({
  className,
  wordmark = true,
}: {
  className?: string;
  wordmark?: boolean;
}) {
  return (
    <span
      className={cn(
        "brand app-wordmark",
        !wordmark && "brand-compact",
        className,
      )}
      aria-label="trqsh"
    >
      <span aria-hidden="true">trqsh</span>
    </span>
  );
}
