import type { Metadata } from "next";
import Link from "next/link";
import { SmartDownload } from "@/components/smart-download";
import { Reveal } from "@/components/reveal";

export const metadata: Metadata = {
  title: "Download trqsh",
  description:
    "Download the trqsh desktop app for Windows, macOS or Linux. Sign in, connect your local app and share a public HTTPS URL.",
};
const steps = [
  {
    title: "Open the app",
    text: "Install trqsh and open it from your applications menu. The tunnel agent is included.",
  },
  {
    title: "Make yourself at home",
    text: "Sign in with GitHub or Google. Your existing trqsh account and saved configuration come with you.",
  },
  {
    title: "Share your first link",
    text: "Keep your local app running, choose its port in New tunnel, and copy your public URL.",
  },
];
export default function DownloadPage() {
  return (
    <div className="shell simple-page">
      <header className="page-introduction">
        <h1 className="concept-heading">Get trqsh.</h1>
        <p>
          Your localhost, ready to share. A small desktop app for Windows, macOS
          and Linux. No terminal required.
        </p>
      </header>
      <Reveal>
        <SmartDownload />
      </Reveal>
      <section className="download-guide">
        <h2>From install to your first URL.</h2>
        <div className="download-steps">
          {steps.map((step, index) => (
            <Reveal as="article" key={step.title} delay={index * 80}>
              <span className="step-number">{index + 1}</span>
              <h3>{step.title}</h3>
              <p>{step.text}</p>
            </Reveal>
          ))}
        </div>
      </section>
      <aside className="guide-note quiet-note">
        <p>
          Already using the old CLI? Your sign-in and configuration in ~/.trqsh
          carry over.{" "}
          <Link href="/docs/installation">Read the installation guide</Link> for
          details.
        </p>
      </aside>
    </div>
  );
}
