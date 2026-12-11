import { dashboardPath } from "@/lib/paths";

export function LoginIllustration() {
  return <svg className="login-drawing" viewBox="0 0 540 290" role="img" aria-label="trqsh welcomes you home, beside your connected local app">
    <g stroke="#1B2347" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
      <path className="login-drawing-cloud" d="M48 65C24 43 45 22 66 28C74 3 113 8 119 31C145 24 160 50 143 65Z" fill="#FFFEF9" />
      <path d="M175 177C225 177 250 175 304 175" fill="none" stroke="#98DCD2" strokeWidth="16" />
      <path className="login-drawing-route" d="M175 177C225 177 250 175 304 175" fill="none" stroke="#1B2347" strokeWidth="2.5" strokeDasharray="6 10" />
      <rect x="29" y="125" width="141" height="91" rx="9" fill="#FFFEF9" />
      <path d="M16 219H183L173 232H27Z" fill="#E8C99B" />
      <path d="M15 234Q255 230 526 235" fill="none" />
      <path d="M379 76L396 99L407 76" fill="#FFD84A" />
      <path d="M298 22Q296 17 307 17H491Q503 17 503 29L505 64Q506 77 493 77H307Q297 76 298 64Z" fill="#FFD84A" />
    </g>
    <image href={dashboardPath("/brand/boby.svg")} x="318" y="105" width="185" height="154" className="login-drawing-boby" />
    <g fontFamily="Shantell Sans" fill="#1B2347" textAnchor="middle">
      <text x="399" y="56" fontSize="24" fontWeight="700">Welcome home.</text>
      <text x="100" y="181" fontSize="30" fontWeight="800">:3000</text>
      <text x="239" y="151" fontSize="16" fontWeight="600">connected</text>
      <text x="267" y="277" fontSize="17" fontWeight="600">Your work has a home here.</text>
    </g>
  </svg>;
}
