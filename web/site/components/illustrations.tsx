import type { SVGProps } from "react";
import { BobySpeech } from "./boby-speech";

export function IllustrationDefs() { return (<svg width="0" height="0" className="illustration-defs" aria-hidden="true"><defs><filter id="sketch-wobble" x="-5%" y="-5%" width="110%" height="110%"><feTurbulence type="fractalNoise" baseFrequency=".025" numOctaves="2" seed="4"></feTurbulence><feDisplacementMap in="SourceGraphic" scale="3.2"></feDisplacementMap></filter><symbol id="sketch-boby-face" viewBox="0 0 120 100"><g stroke="#1B2347" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round">
    <circle cx="25" cy="18" r="10.5" fill="#E8C99B" />
    <circle cx="96" cy="18" r="10.5" fill="#E8C99B" />
    <path d="M15 49C14 24 33 10 59 11C85 9 107 25 106 49C107 73 88 86 60 87C34 87 15 75 15 49Z" fill="#E8C99B" />
    <ellipse cx="60" cy="62" rx="21" ry="14.5" fill="#F7E7C4" strokeWidth="2.2" />
    <path d="M52 53Q60 49 68 53Q67 59 60 61Q53 59 52 53Z" fill="#1B2347" stroke="none" />
    <path d="M60 61V68M52 68Q60 76 68 68" fill="none" strokeWidth="2.2" />
    <path d="M33 58L11 53M32 64L8 64M34 70L13 77M87 58L109 53M88 64L112 64M86 70L108 77" fill="none" strokeWidth="2" />
    <circle cx="40" cy="41" r="4.2" fill="#1B2347" stroke="none" />
    <circle cx="80" cy="41" r="4.2" fill="#1B2347" stroke="none" />
  </g></symbol><symbol id="sketch-boby" viewBox="0 0 120 100"><g stroke="#1B2347" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round"><path d="M43 100Q43 79 60 78Q78 79 78 100Z" fill="#98D9D0" /><path d="M52 85Q60 96 69 85" fill="#F7E7C4" /></g><use href="#sketch-boby-face" width="120" height="100" /></symbol></defs></svg>); }

export function Boby(props: SVGProps<SVGSVGElement>) { return <svg viewBox="0 0 120 100" aria-hidden="true" {...props}><use href="#sketch-boby" width="120" height="100" /></svg>; }

export function TunnelIllustration() { return (<svg viewBox="0 0 640 430" role="img" aria-label="trqsh connects your local app to its public web address through a private tunnel" className="tunnel-illustration"><desc>trqsh writes “Hi, I am trqsh”, erases the greeting, then writes tidy-otter.trqsh.uz.</desc><defs><pattern id="dt" width="14" height="14" patternUnits="userSpaceOnUse"><circle cx="3" cy="3" r="1.4" fill="#B9BEAE"></circle></pattern><path id="pp" d="M110 262C110 346 190 354 300 354S505 346 505 262V238" fill="none"></path></defs>
<rect y="272" width="640" height="158" fill="url(#dt)"></rect>
<g filter="url(#sketch-wobble)" stroke="#1B2347" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round"><path className="illustration-cloud" d="M40 92a22 22 0 0 1 8-38a28 28 0 0 1 52-4a24 24 0 0 1 28 34a14 14 0 0 1-4 8z" fill="#FFFEF9"></path><path d="M0 262C90 254 190 270 300 262S560 256 640 264" fill="none"></path>
<use href="#pp" stroke="#1B2347" strokeWidth="40"></use><use href="#pp" stroke="#FFFEF9" strokeWidth="32"></use><use href="#pp" stroke="#43C0B2" strokeOpacity=".55" strokeWidth="32"></use>
<rect x="44" y="172" width="132" height="82" rx="8" fill="#FFFEF9"></rect><path d="M26 256H194L184 268H36Z" fill="#E8C79B"></path>
<path d="M452 120L478 153L488 120Z" fill="#FFD84A"></path><rect className="illustration-address" x="330" y="58" width="262" height="62" rx="16" fill="#FFD84A"></rect>
<circle className="tunnel-packet" r="9" fill="#FFD84A"></circle></g>
<use href="#sketch-boby-face" x="427" y="136" width="156" height="130"></use>
<g fontFamily="Shantell Sans" fill="#1B2347"><text x="60" y="226" fontSize="34" fontWeight="800">:3000</text><text x="26" y="152" fontSize="17" fontWeight="600">your app stays here</text><rect x="190" y="384" width="150" height="26" fill="#F7F6EF"></rect><text x="265" y="403" fontSize="16" fontWeight="600" textAnchor="middle">private tunnel</text></g><BobySpeech /></svg>); }

export function FeatureIllustration1() { return (<svg width="130" height="100" viewBox="0 0 130 100" aria-hidden="true"><g filter="url(#sketch-wobble)" stroke="#1B2347" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" fill="none"><rect x="42" y="6" width="46" height="88" rx="9" fill="#FFFEF9"></rect><path d="M52 22h26M52 34h26M52 46h16"></path><circle cx="96" cy="26" r="14" fill="#FFD84A"></circle><path d="M89 26l5 6 10-12"></path></g></svg>); }

export function FeatureIllustration2() { return (<svg width="130" height="100" viewBox="0 0 130 100" aria-hidden="true"><g filter="url(#sketch-wobble)" stroke="#1B2347" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" fill="none"><rect x="8" y="30" width="54" height="38" rx="4" fill="#FFFEF9"></rect><path d="M8 32l27 20 27-20M68 49h22M82 41l8 8-8 8"></path><rect x="98" y="24" width="28" height="50" rx="4" fill="#FFD84A"></rect></g></svg>); }

export function FeatureIllustration3() { return (<svg width="130" height="100" viewBox="0 0 130 100" aria-hidden="true"><g filter="url(#sketch-wobble)" stroke="#1B2347" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" fill="none"><rect x="14" y="12" width="102" height="72" rx="8" fill="#1B2347"></rect><path d="M28 36l10 6-10 6M46 50h20" stroke="#7FE0D8"></path><rect x="78" y="52" width="28" height="24" rx="4" fill="#FFD84A"></rect><path d="M84 52v-8a8 8 0 0 1 16 0v8"></path></g></svg>); }
