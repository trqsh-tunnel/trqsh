import Link from "next/link";
import { CommandStrip } from "./command-strip";
import { GuideSearch } from "./guide-search";
import { Reveal } from "./reveal";

const steps: { title: string; text: string; command?: string; note?: string }[] = [
  {
    title: "Start your local app",
    text: "Run your project as you normally do and keep it running. No project handy? This starts a test server.",
    command: "python -m http.server 3000 --bind 127.0.0.1",
    note: "Any server works. This one only needs Python.",
  },
  {
    title: "Open trqsh and sign in",
    text: "Install the desktop app, choose Continue in browser, and approve the sign-in with GitHub or Google.",
    note: "Opening tunnels needs a plan. Your first one starts with a free trial.",
  },
  {
    title: "Start the tunnel",
    text: "Choose New tunnel, keep HTTP, enter 3000 and press Start tunnel.",
    note: "Replace 3000 with your app’s port.",
  },
  {
    title: "Check the full path",
    text: "Copy the public URL from the tunnel card and open it. The request appears in the Inspector.",
    note: "Hostnames in these docs are placeholders. Use the URL on your tunnel card.",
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
              {step.command && <CommandStrip command={step.command} />}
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
