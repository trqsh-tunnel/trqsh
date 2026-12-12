import { readFile } from "node:fs/promises";
import path from "node:path";
import { ImageResponse } from "next/og";
import { site } from "@/lib/site";

export const alt = `${site.name} — ${site.tagline}`;
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

export default async function OpenGraphImage() {
  const logo = await readFile(
    path.join(process.cwd(), "public/trqsh-logo.png"),
  );
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          background: "#F7F6EF",
          color: "#1B2347",
          padding: "54px 68px",
          display: "flex",
          flexDirection: "column",
          justifyContent: "space-between",
        }}
      >
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
          }}
        >
          <span style={{ fontSize: 48, fontWeight: 700, letterSpacing: -2 }}>
            trqsh.
          </span>
          <span style={{ fontSize: 19, letterSpacing: 3, color: "#626B7D" }}>
            LOCAL WORK. OPEN POSSIBILITIES.
          </span>
        </div>
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            gap: 35,
          }}
        >
          <div
            style={{
              display: "flex",
              flexDirection: "column",
              fontSize: 83,
              fontWeight: 700,
              letterSpacing: -4,
              lineHeight: 1.08,
            }}
          >
            <span>Run it here.</span>
            <span>Share the link.</span>
          </div>
          <img
            src={`data:image/png;base64,${logo.toString("base64")}`}
            width={290}
            height={290}
            alt=""
          />
        </div>
        <div
          style={{
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            fontSize: 24,
          }}
        >
          <div
            style={{
              display: "flex",
              background: "#FFD84A",
              border: "2px solid #1B2347",
              borderRadius: 13,
              padding: "17px 25px",
              fontFamily: "monospace",
            }}
          >
            $ trqsh http 3000
          </div>
          <span style={{ color: "#326E69" }}>
            Your localhost, live on the internet.
          </span>
        </div>
      </div>
    ),
    size,
  );
}
