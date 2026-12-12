import { cn } from "@/lib/utils";

export function Brand({
  compact = false,
  className,
}: {
  compact?: boolean;
  className?: string;
}) {
  return (
    <div className={cn("brand", className)} aria-label="trqsh">
      <img src="/brand/trqsh.png" alt="" draggable={false} />
      {!compact && (
        <span>
          trqsh<span className="brand-period">.</span>
        </span>
      )}
    </div>
  );
}

export function TunnelDrawing({ className }: { className?: string }) {
  return (
    <svg
      className={cn("tunnel-drawing", className)}
      viewBox="0 0 440 235"
      fill="none"
      aria-hidden="true"
    >
      <g
        stroke="#1B2347"
        strokeWidth="2.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path
          d="M55 158C55 220 112 215 210 215S347 220 347 158"
          strokeWidth="25"
        />
        <path
          d="M55 158C55 220 112 215 210 215S347 220 347 158"
          stroke="#98D9D0"
          strokeWidth="20"
        />
        <path d="M15 156Q210 151 422 157" />
        <rect x="25" y="87" width="103" height="66" rx="7" fill="#FFFEF9" />
        <path d="M15 153H139L129 163H25Z" fill="#E8C99B" />
        <path
          d="M42 70C25 53 39 37 56 41C65 19 91 23 99 43C119 37 133 56 122 70Z"
          fill="#FFFEF9"
        />
        <rect x="260" y="18" width="159" height="44" rx="11" fill="#FFD84A" />
        <path d="M324 62L341 81L347 62" fill="#FFD84A" />
      </g>
      <text
        x="77"
        y="129"
        textAnchor="middle"
        fontFamily="Shantell Sans, sans-serif"
        fontSize="23"
        fontWeight="700"
        fill="#1B2347"
      >
        :3000
      </text>
      <text
        x="339"
        y="46"
        textAnchor="middle"
        fontFamily="Shantell Sans, sans-serif"
        fontSize="15"
        fontWeight="600"
        fill="#1B2347"
      >
        hello, world.
      </text>
      <image href="/brand/trqsh.svg" x="287" y="76" width="118" height="85" />
      <circle
        className="drawing-packet"
        r="4"
        fill="#FFD84A"
        stroke="#1B2347"
        strokeWidth="1.5"
      >
        <animateMotion
          dur="4s"
          repeatCount="indefinite"
          path="M55 158C55 220 112 215 210 215S347 220 347 158"
        />
      </circle>
    </svg>
  );
}
