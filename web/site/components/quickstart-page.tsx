import Link from "next/link";
import { CommandStrip } from "./command-strip";
import { GuideSearch } from "./guide-search";
import { Reveal } from "./reveal";

const steps = [
  {
    title: "Start your local app",
    text: "Run it in its own terminal and keep it running.",
    command: "python -m http.server 3000 --bind 127.0.0.1",
    note: "Any server works. This one only needs Python.",
  },
  {
    title: "Open trqsh and sign in",
    text: "In another terminal, start the console and approve the sign-in in your browser.",
    command: "trqsh",
    secondary: "/login",
  },
  {
    title: "Start the tunnel",
    text: "Point trqsh at your port and copy the URL it prints.",
    command: "/http 3000",
    note: "Replace 3000 with your app’s port.",
  },
  {
    title: "Check the full path",
    text: "Open the URL in a browser, or request it from a terminal.",
    command: "curl -I https://YOUR-ASSIGNED-HOST/",
    note: "Hostnames in these docs are placeholders. Use the URL trqsh printed.",
  },
];

export function QuickstartPage() {
  return (
    <div className="shell docs-page">
      <p className="docs-breadcrumb">
        <Link href="/docs">Docs</Link> / Getting started / 5 min read
      </p>
      <div className="docs-title-row">
        <h1 className="concept-heading">Quickstart</h1>
        <GuideSearch />
      </div>
      <p className="docs-introduction">
        Create a public HTTPS URL for a service on your computer. Your app stays
        local; trqsh carries traffic from the edge to it.
      </p>
      <div className="quickstart-steps">
        {steps.map((step, index) => (
          <Reveal
            as="section"
            className="quickstart-step"
            key={step.title}
            delay={index * 60}
          >
            <span className="step-number" aria-hidden="true">
              {index + 1}
            </span>
            <div className="step-body">
              <h2>{step.title}</h2>
              <p>{step.text}</p>
              <CommandStrip command={step.command} secondary={step.secondary} />
            </div>
            {step.note ? (
              <aside className="guide-note">
                <p>{step.note}</p>
              </aside>
            ) : (
              <span />
            )}
          </Reveal>
        ))}
      </div>
      <p className="docs-next">
        Next: <Link href="/docs/installation">Installation</Link>
      </p>
    </div>
  );
}
