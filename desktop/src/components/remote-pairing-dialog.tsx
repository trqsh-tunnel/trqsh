import { useEffect, useState } from "react";
import QRCode from "qrcode";
import { QrCode, X } from "lucide-react";
import { agent, type RemoteStart } from "@/lib/agent";
import { friendlyError } from "@/lib/errors";
import { useToast } from "./ui/toast";
import { Dialog } from "./ui/dialog";
import { Button } from "./ui/button";
import { InlineAlert } from "./ui/inline-alert";
import { Spinner } from "./ui/spinner";

/** QR remote-pairing dialog (plan/13 Phase 2 follow-up).
 *  Starts a pairing session on the agent (POST /remote/start), renders the
 *  pairing URL as a QR code for the phone to scan, and can stop the session.
 *  State publishing + phone-command execution live in App.tsx (they must run
 *  even while this dialog is closed). */
export function RemotePairingDialog({
  open,
  onClose,
  pairing,
  onPairingChange,
}: {
  open: boolean;
  onClose: () => void;
  pairing: RemoteStart | null;
  onPairingChange: (p: RemoteStart | null) => void;
}) {
  const toast = useToast();
  const [qr, setQr] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Start a session when the dialog opens without one.
  useEffect(() => {
    if (!open || pairing || starting) return;
    let alive = true;
    setStarting(true);
    setError(null);
    agent
      .remoteStart()
      .then((s) => {
        if (!alive) return;
        onPairingChange(s);
      })
      .catch((e) => {
        if (alive) setError(friendlyError(e));
      })
      .finally(() => alive && setStarting(false));
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, pairing]);

  // Render the QR whenever the pairing URL changes.
  useEffect(() => {
    if (!pairing) {
      setQr(null);
      return;
    }
    let alive = true;
    QRCode.toDataURL(pairing.url, { width: 220, margin: 1 })
      .then((data) => alive && setQr(data))
      .catch(() => alive && setQr(null));
    return () => {
      alive = false;
    };
  }, [pairing]);

  const stop = async () => {
    setStopping(true);
    try {
      await agent.remoteStop();
      onPairingChange(null);
      toast.success("Pairing stopped");
    } catch (e) {
      toast.error("Couldn't stop pairing", { description: friendlyError(e) });
    } finally {
      setStopping(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Pair a phone"
      description="Scan with your phone camera to monitor and control tunnels remotely. Anyone with this code can run basic tunnel commands — treat it like a password."
    >
      <div className="flex flex-col items-center gap-4">
        {error && <InlineAlert className="w-full">{error}</InlineAlert>}

        {starting && !pairing ? (
          <div className="flex items-center gap-2 py-8 text-sm text-secondary">
            <Spinner /> Starting pairing…
          </div>
        ) : pairing ? (
          <>
            {qr ? (
              <img src={qr} alt="Pairing QR code" className="size-52 rounded-md bg-white p-1" />
            ) : (
              <div className="flex size-52 items-center justify-center rounded-md border border-border text-muted">
                <QrCode className="size-10" />
              </div>
            )}
            <div className="text-center">
              <p className="text-[11px] uppercase tracking-wide text-muted">Pairing code</p>
              <p className="mt-1 font-mono text-2xl font-semibold tracking-[0.3em]">{pairing.code}</p>
              <p className="mt-2 text-xs text-muted">
                Expires{" "}
                {pairing.expires_at
                  ? new Date(pairing.expires_at).toLocaleTimeString([], {
                      hour: "2-digit",
                      minute: "2-digit",
                    })
                  : "soon"}
              </p>
              <p className="mt-1 break-all font-mono text-[11px] text-secondary">{pairing.url}</p>
            </div>
          </>
        ) : (
          !error && (
            <div className="py-8 text-sm text-muted">No active pairing.</div>
          )
        )}

        <div className="flex w-full justify-end gap-2">
          {pairing && (
            <Button variant="danger" onClick={stop} disabled={stopping}>
              {stopping ? <Spinner /> : <X />}
              Stop pairing
            </Button>
          )}
          <Button variant="secondary" onClick={onClose}>
            Close
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
