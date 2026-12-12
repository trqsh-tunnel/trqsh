import { useEffect, useRef, useState } from "react";
import { Check, Copy } from "lucide-react";
import { Button, type ButtonProps } from "./ui/button";
import { cn } from "@/lib/utils";
import { useToast } from "./ui/toast";

async function writeClipboard(text: string) {
  // The WebView exposes the standard async clipboard in the secure app origin;
  // no native bridge needed.
  await navigator.clipboard.writeText(text);
}

/** Copies `value`, flashing a check for 1.2s. Icon-only by default. */
export function CopyButton({
  value,
  label,
  className,
  variant = "ghost",
  size = "icon",
  onCopied,
}: {
  value: string;
  label?: string;
  className?: string;
  variant?: ButtonProps["variant"];
  size?: ButtonProps["size"];
  onCopied?: () => void;
}) {
  const [copied, setCopied] = useState(false);
  const toast = useToast();
  const resetTimer = useRef<ReturnType<typeof setTimeout> | undefined>(
    undefined,
  );
  useEffect(() => () => clearTimeout(resetTimer.current), []);
  return (
    <Button
      type="button"
      variant={variant}
      size={label ? "sm" : size}
      className={cn(className)}
      aria-label={copied ? "Copied" : label || "Copy to clipboard"}
      onClick={async () => {
        try {
          await writeClipboard(value);
          setCopied(true);
          onCopied?.();
          clearTimeout(resetTimer.current);
          resetTimer.current = setTimeout(() => setCopied(false), 1200);
        } catch {
          toast.error("Couldn't copy", {
            description: "Select the text and copy it manually.",
          });
        }
      }}
      title="Copy"
    >
      {copied ? <Check className="text-good" /> : <Copy />}
      {label && <span>{copied ? "Copied" : label}</span>}
    </Button>
  );
}
