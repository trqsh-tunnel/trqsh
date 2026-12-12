import type { CSSProperties } from "react";

const HOLD_MS = 12_000;
const WRITE_PROMPT_MS = 1550;
const WRITE_ADDRESS_MS = 2450;
const ERASE_MS = 620;
const GAP_MS = 300;
const ADDRESS_START_MS = WRITE_PROMPT_MS + HOLD_MS + ERASE_MS + GAP_MS;
const CYCLE_MS =
  ADDRESS_START_MS + WRITE_ADDRESS_MS + HOLD_MS + ERASE_MS + GAP_MS;

// Single-stroke lettering gives the bubble a real pen-drawn reveal. Keeping
// the paths in SVG also makes the finished message crisp on small screens.
const glyphs: Record<string, { width: number; strokes: string[] }> = {
  H: {
    width: 19,
    strokes: ["M3 3Q2 14 2 25", "M17 2Q16 15 17 25", "M2 14Q9 13 17 13"],
  },
  I: { width: 12, strokes: ["M1 4L11 3", "M6 4L5 25", "M1 25L11 24"] },
  B: {
    width: 18,
    strokes: ["M3 3L2 25", "M3 3C20 0 20 14 3 14C22 10 22 29 2 25"],
  },
  a: {
    width: 14,
    strokes: ["M12 15C9 9 2 11 2 19C2 27 11 28 12 18", "M12 12Q11 20 13 25"],
  },
  b: {
    width: 15,
    strokes: ["M3 2Q1 14 2 25", "M2 17C11 6 19 21 10 25Q5 27 2 23"],
  },
  d: {
    width: 15,
    strokes: ["M12 15C8 9 1 12 2 20C3 28 11 26 12 19", "M13 2Q11 15 13 25"],
  },
  e: {
    width: 14,
    strokes: ["M2 18Q10 20 12 15C15 8 1 10 2 20C3 27 10 28 14 23"],
  },
  h: { width: 15, strokes: ["M3 2Q1 14 2 25", "M2 18C6 8 14 9 14 19L14 25"] },
  i: { width: 6, strokes: ["M3 12Q2 19 3 25", "M3 5L3.1 5.1"] },
  m: {
    width: 23,
    strokes: [
      "M2 12L2 25",
      "M2 18C5 8 12 10 12 18L12 25",
      "M12 18C15 9 22 10 22 19L22 25",
    ],
  },
  o: {
    width: 15,
    strokes: ["M11 12C3 9 0 17 3 23C6 29 15 25 14 18Q14 14 11 12"],
  },
  q: {
    width: 15,
    strokes: ["M12 14C6 8 0 14 2 21C4 28 12 25 12 18", "M13 12L11 33"],
  },
  r: { width: 11, strokes: ["M3 12Q2 18 2 25", "M3 18Q6 9 11 13"] },
  s: { width: 13, strokes: ["M12 13C5 8 0 16 7 18C18 21 10 29 2 24"] },
  t: { width: 12, strokes: ["M7 3L5 20Q4 28 12 24", "M1 12L12 11"] },
  u: {
    width: 15,
    strokes: ["M2 12L2 20C2 29 13 26 13 18", "M13 12Q12 20 14 25"],
  },
  y: { width: 15, strokes: ["M2 12Q2 28 11 22", "M13 12C10 27 12 35 3 33"] },
  z: { width: 14, strokes: ["M2 13Q7 11 13 13L2 25Q9 23 14 25"] },
  l: { width: 7, strokes: ["M4 2L3 25"] },
  n: { width: 15, strokes: ["M2 12L2 25", "M2 18C5 9 13 9 13 18L13 25"] },
  k: { width: 14, strokes: ["M3 2L2 25", "M13 12L3 20", "M7 17L14 25"] },
  "-": { width: 11, strokes: ["M2 18L10 17"] },
  ".": { width: 5, strokes: ["M2 25L2.1 25.1"] },
  ",": { width: 5, strokes: ["M3 25L1 30"] },
  " ": { width: 8, strokes: [] },
};

function Lettering({
  text,
  name,
  start,
  duration,
}: {
  text: string;
  name: string;
  start: number;
  duration: number;
}) {
  const letters = Array.from(text, (character) => glyphs[character]);
  const width = letters.reduce((sum, letter) => sum + letter.width + 2, -2);
  const strokeCount = letters.reduce(
    (sum, letter) => sum + letter.strokes.length,
    0,
  );
  const scale = Math.min(0.84, 224 / width);
  const strokeTime = duration / strokeCount;
  const eraserTime = ERASE_MS / strokeCount;
  const eraseAt = start + duration + HOLD_MS;
  const percent = (time: number) => `${((time / CYCLE_MS) * 100).toFixed(6)}%`;
  const keyframes: string[] = [];
  let x = 0;
  let strokeIndex = 0;
  const drawing = letters.map((letter, letterIndex) => {
    const letterX = x;
    x += letter.width + 2;
    return (
      <g key={letterIndex} transform={`translate(${letterX} 0)`}>
        {letter.strokes.map((d, index) => {
          const n = strokeIndex++;
          const animationName = `endpoint-${name}-stroke-${n}`;
          const writeStart = start + n * strokeTime;
          const writeEnd = writeStart + strokeTime;
          const eraseStart = eraseAt + (strokeCount - n - 1) * eraserTime;
          const eraseEnd = eraseStart + eraserTime;
          keyframes.push(
            `@keyframes ${animationName}{0%,${percent(writeStart)}{stroke-dashoffset:1}${percent(writeEnd)},${percent(eraseStart)}{stroke-dashoffset:0}${percent(eraseEnd)},100%{stroke-dashoffset:1}}`,
          );
          return (
            <path
              key={index}
              d={d}
              pathLength={1}
              className="endpoint-ink"
              style={
                {
                  "--ink-motion": animationName,
                  "--ink-cycle": `${CYCLE_MS}ms`,
                } as CSSProperties
              }
            />
          );
        })}
      </g>
    );
  });
  return (
    <>
      <style>{keyframes.join("\n")}</style>
      <g
        transform={`translate(${461 - (width * scale) / 2} ${94 - 25 * scale}) scale(${scale})`}
      >
        {drawing}
      </g>
    </>
  );
}

export function EndpointAddress() {
  return (
    <g className="endpoint-speech" aria-hidden="true" data-hold-ms={HOLD_MS}>
      <g className="endpoint-prompt">
        <Lettering
          text="share this link"
          name="prompt"
          start={0}
          duration={WRITE_PROMPT_MS}
        />
      </g>
      <g className="endpoint-address">
        <Lettering
          text="tidy-otter.trqsh.uz"
          name="address"
          start={ADDRESS_START_MS}
          duration={WRITE_ADDRESS_MS}
        />
      </g>
    </g>
  );
}
