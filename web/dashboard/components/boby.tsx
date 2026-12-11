import { dashboardPath } from "@/lib/paths";

export function Boby({ className, width = 120, height = 100 }: { className?: string; width?: number; height?: number }) {
  // SVG stays vector at every size, with no external image request.
  // eslint-disable-next-line @next/next/no-img-element
  return <img src={dashboardPath("/brand/boby.svg")} width={width} height={height} className={className} alt="" aria-hidden="true" />;
}
