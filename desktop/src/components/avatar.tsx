import { useState } from "react";
import { cn } from "@/lib/utils";

/** Profile picture with the name's initial as the fallback, so a blocked or
 *  missing image never shows as a broken icon. */
export function Avatar({
  src,
  name,
  className,
}: {
  src?: string;
  name: string;
  className?: string;
}) {
  const [failed, setFailed] = useState<string | null>(null);
  if (src && failed !== src) {
    return (
      <img
        src={src}
        alt=""
        referrerPolicy="no-referrer"
        onError={() => setFailed(src)}
        className={cn("shrink-0 object-cover", className)}
      />
    );
  }
  return (
    <span className={cn("grid shrink-0 place-items-center", className)}>
      {name.trim().charAt(0).toUpperCase() || "?"}
    </span>
  );
}
