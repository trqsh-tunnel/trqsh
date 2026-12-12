import { Brand } from "./brand";

export function Splash({
  message = "Getting your workspace ready…",
}: {
  message?: string;
}) {
  return (
    <div data-tauri-drag-region className="splash-screen animate-boot">
      <Brand />
      <p role="status">{message}</p>
      <div className="splash-progress">
        <span className="splash-bar" />
      </div>
      <small>LOCAL WORK. OPEN POSSIBILITIES.</small>
    </div>
  );
}
