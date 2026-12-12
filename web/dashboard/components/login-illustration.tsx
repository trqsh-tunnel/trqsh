export function LoginIllustration() {
  return (
    <svg
      className="login-drawing"
      viewBox="0 0 540 290"
      role="img"
      aria-label="Your local application connected to a public web address"
    >
      <g
        stroke="#1B2347"
        strokeWidth="3"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path
          className="login-drawing-cloud"
          d="M48 65C24 43 45 22 66 28C74 3 113 8 119 31C145 24 160 50 143 65Z"
          fill="#FFFEF9"
        />
        <path
          d="M175 177C225 177 250 175 304 175"
          fill="none"
          stroke="#98DCD2"
          strokeWidth="16"
        />
        <path
          className="login-drawing-route"
          d="M175 177C225 177 250 175 304 175"
          fill="none"
          stroke="#1B2347"
          strokeWidth="2.5"
          strokeDasharray="6 10"
        />
        <rect x="29" y="125" width="141" height="91" rx="9" fill="#FFFEF9" />
        <path d="M16 219H183L173 232H27Z" fill="#E8C99B" />
        <path d="M15 234Q255 230 526 235" fill="none" />

        <path
          d="M298 22Q296 17 307 17H491Q503 17 503 29L505 64Q506 77 493 77H307Q297 76 298 64Z"
          fill="#FFD84A"
        />
      </g>
      <g stroke="#1B2347" strokeWidth="3" strokeLinecap="round">
        <rect x="310" y="110" width="193" height="123" rx="10" fill="#FFFEF9" />
        <path d="M310 136H503" />
        <circle cx="326" cy="123" r="3" fill="#98D9D0" />
        <circle cx="339" cy="123" r="3" fill="#FFD84A" />
      </g>
      <text
        x="406"
        y="193"
        fontFamily="Shantell Sans"
        fontSize="34"
        fontWeight="700"
        textAnchor="middle"
        fill="#1B2347"
      >
        trqsh
      </text>
      <g fontFamily="Shantell Sans" fill="#1B2347" textAnchor="middle">
        <text x="399" y="56" fontSize="24" fontWeight="700">
          Welcome home.
        </text>
        <text x="100" y="181" fontSize="30" fontWeight="800">
          :3000
        </text>
        <text x="239" y="151" fontSize="16" fontWeight="600">
          connected
        </text>
        <text x="267" y="277" fontSize="17" fontWeight="600">
          Your work has a home here.
        </text>
      </g>
    </svg>
  );
}
