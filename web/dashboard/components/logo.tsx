import { cn } from "@/lib/utils";
import logo from "@/public/trqsh-logo.png";

export function Logo({
  className,
  wordmark = true,
}: {
  className?: string;
  wordmark?: boolean;
}) {
  return (
    <span className={cn("brand app-wordmark", className)} aria-label="trqsh">
      <img src={logo.src} width={40} height={40} alt="" />
      {wordmark && <span aria-hidden="true">trqsh</span>}
    </span>
  );
}
