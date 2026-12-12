import { EndpointAddress } from "./endpoint-address";

export function IllustrationDefs() {
  return (
    <svg width="0" height="0" className="illustration-defs" aria-hidden="true">
      <defs>
        <filter id="sketch-wobble" x="-5%" y="-5%" width="110%" height="110%">
          <feTurbulence
            type="fractalNoise"
            baseFrequency=".025"
            numOctaves="2"
            seed="4"
          ></feTurbulence>
          <feDisplacementMap in="SourceGraphic" scale="3.2"></feDisplacementMap>
        </filter>
      </defs>
    </svg>
  );
}

export function TunnelIllustration() {
  return (
    <svg
      viewBox="0 0 640 430"
      role="img"
      aria-label="trqsh connects your local app to its public web address through a private tunnel"
      className="tunnel-illustration"
    >
      <desc>
        Your local app connects through a private tunnel to a public browser
        address.
      </desc>
      <defs>
        <pattern id="dt" width="14" height="14" patternUnits="userSpaceOnUse">
          <circle cx="3" cy="3" r="1.4" fill="#B9BEAE"></circle>
        </pattern>
        <path
          id="pp"
          d="M110 262C110 346 190 354 300 354S505 346 505 262V238"
          fill="none"
        ></path>
      </defs>
      <rect y="272" width="640" height="158" fill="url(#dt)"></rect>
      <g
        filter="url(#sketch-wobble)"
        stroke="#1B2347"
        strokeWidth="3"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path
          className="illustration-cloud"
          d="M40 92a22 22 0 0 1 8-38a28 28 0 0 1 52-4a24 24 0 0 1 28 34a14 14 0 0 1-4 8z"
          fill="#FFFEF9"
        ></path>
        <path
          d="M0 262C90 254 190 270 300 262S560 256 640 264"
          fill="none"
        ></path>
        <use href="#pp" stroke="#1B2347" strokeWidth="40"></use>
        <use href="#pp" stroke="#FFFEF9" strokeWidth="32"></use>
        <use
          href="#pp"
          stroke="#43C0B2"
          strokeOpacity=".55"
          strokeWidth="32"
        ></use>
        <rect
          x="44"
          y="172"
          width="132"
          height="82"
          rx="8"
          fill="#FFFEF9"
        ></rect>
        <path d="M26 256H194L184 268H36Z" fill="#E8C79B"></path>
        <rect
          className="illustration-address"
          x="330"
          y="58"
          width="262"
          height="62"
          rx="16"
          fill="#FFD84A"
        ></rect>
        <circle className="tunnel-packet" r="9" fill="#FFD84A"></circle>
      </g>
      <g
        stroke="#1B2347"
        strokeWidth="3"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <rect x="417" y="160" width="176" height="101" rx="10" fill="#FFFEF9" />
        <path d="M417 183H593" />
        <circle cx="431" cy="172" r="3" fill="#98D9D0" />
        <circle cx="444" cy="172" r="3" fill="#FFD84A" />
      </g>
      <text
        x="505"
        y="228"
        textAnchor="middle"
        fontFamily="Shantell Sans"
        fontWeight="700"
        fontSize="28"
        fill="#1B2347"
      >
        trqsh
      </text>
      <g fontFamily="Shantell Sans" fill="#1B2347">
        <text x="60" y="226" fontSize="34" fontWeight="800">
          :3000
        </text>
        <text x="26" y="152" fontSize="17" fontWeight="600">
          your app stays here
        </text>
        <rect x="190" y="384" width="150" height="26" fill="#F7F6EF"></rect>
        <text
          x="265"
          y="403"
          fontSize="16"
          fontWeight="600"
          textAnchor="middle"
        >
          private tunnel
        </text>
      </g>
      <EndpointAddress />
    </svg>
  );
}

export function FeatureIllustration1() {
  return (
    <svg width="130" height="100" viewBox="0 0 130 100" aria-hidden="true">
      <g
        filter="url(#sketch-wobble)"
        stroke="#1B2347"
        strokeWidth="3"
        strokeLinecap="round"
        strokeLinejoin="round"
        fill="none"
      >
        <rect x="42" y="6" width="46" height="88" rx="9" fill="#FFFEF9"></rect>
        <path d="M52 22h26M52 34h26M52 46h16"></path>
        <circle cx="96" cy="26" r="14" fill="#FFD84A"></circle>
        <path d="M89 26l5 6 10-12"></path>
      </g>
    </svg>
  );
}

export function FeatureIllustration2() {
  return (
    <svg width="130" height="100" viewBox="0 0 130 100" aria-hidden="true">
      <g
        filter="url(#sketch-wobble)"
        stroke="#1B2347"
        strokeWidth="3"
        strokeLinecap="round"
        strokeLinejoin="round"
        fill="none"
      >
        <rect x="8" y="30" width="54" height="38" rx="4" fill="#FFFEF9"></rect>
        <path d="M8 32l27 20 27-20M68 49h22M82 41l8 8-8 8"></path>
        <rect x="98" y="24" width="28" height="50" rx="4" fill="#FFD84A"></rect>
      </g>
    </svg>
  );
}

export function FeatureIllustration3() {
  return (
    <svg width="130" height="100" viewBox="0 0 130 100" aria-hidden="true">
      <g
        filter="url(#sketch-wobble)"
        stroke="#1B2347"
        strokeWidth="3"
        strokeLinecap="round"
        strokeLinejoin="round"
        fill="none"
      >
        <rect
          x="14"
          y="12"
          width="102"
          height="72"
          rx="8"
          fill="#1B2347"
        ></rect>
        <path d="M28 36l10 6-10 6M46 50h20" stroke="#7FE0D8"></path>
        <rect x="78" y="52" width="28" height="24" rx="4" fill="#FFD84A"></rect>
        <path d="M84 52v-8a8 8 0 0 1 16 0v8"></path>
      </g>
    </svg>
  );
}
