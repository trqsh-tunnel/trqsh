import { useState } from "react";
import { DownloadCloud, X } from "lucide-react";
import { agent } from "@/lib/agent";
import { friendlyError } from "@/lib/errors";
import { installUpdate, type AvailableUpdate } from "@/lib/updater";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";

/** The bar along the bottom of the window when a new version is ready. */
export function UpdateBar({
  update,
  onDismiss,
}: {
  update: AvailableUpdate;
  onDismiss: () => void;
}) {
  const [installing, setInstalling] = useState(false);
  const [percent, setPercent] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);

  const install = async () => {
    setError(null);
    setPercent(null);
    setInstalling(true);
    try {
      await installUpdate(setPercent);
    } catch (e) {
      setError(friendlyError(e));
      setInstalling(false);
    }
  };

  const manual = !update.inApp || !!error;

  return (
    <div className="update-bar" role="status">
      <DownloadCloud className="size-4 shrink-0" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="truncate">
          {installing ? (
            percent === 100 ? (
              "Installing. trqsh will reopen."
            ) : (
              `Downloading version ${update.version}${percent === null ? "" : ` · ${percent}%`}`
            )
          ) : error ? (
            `Couldn't update: ${error}`
          ) : (
            <>
              Version <strong>{update.version}</strong> is ready.
              {update.inApp && " Running tunnels stop while trqsh restarts."}
            </>
          )}
        </p>
        {installing && (
          <div className="update-progress">
            <span style={{ width: `${percent ?? 5}%` }} />
          </div>
        )}
      </div>
      {installing ? (
        <Spinner />
      ) : (
        <>
          <Button
            size="sm"
            onClick={manual ? () => agent.openURL(update.url) : install}
          >
            {manual ? "Download" : "Update now"}
          </Button>
          <button
            onClick={onDismiss}
            aria-label="Dismiss update"
            className="text-muted transition-colors hover:text-foreground"
          >
            <X className="size-4" />
          </button>
        </>
      )}
    </div>
  );
}
