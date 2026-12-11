import type { Metadata } from "next";
import Link from "next/link";
import { ArrowRight, ArrowUpRight, MonitorDown, Radio, ScanLine, AppWindow, ChevronDown, Terminal } from "lucide-react";
import { SmartDownload } from "@/components/smart-download";
import { CodeBlock } from "@/components/code-block";
import { site } from "@/lib/site";
import { desktopReleaseUrl } from "@/lib/downloads";
import { AnimatedText } from "@/components/animated-text";
import { Reveal } from "@/components/reveal";

export const metadata: Metadata = {
  title: "Download the desktop app",
  description: "Install the trqsh desktop app on Windows, macOS or Linux. Sign in, start a tunnel and inspect traffic from one workspace — no terminal required.",
};
const features = [
  { icon: AppWindow, title: "Tunnels, visually", text: "Start, stop and copy public URLs for HTTP, TCP and UDP services from the app." },
  { icon: Radio, title: "HTTP, TCP & UDP", text: "Connect local apps and services with the protocols your plan supports." },
  { icon: ScanLine, title: "Inspect local requests", text: "See HTTP requests reaching your app and replay them while debugging." },
];
const faqs = [
  { question: "Which installer should I choose?", answer: "Pick your operating system above. On macOS the .dmg is a universal binary for Apple Silicon and Intel. On Windows choose the .exe setup or the .msi. On Linux take the AppImage for a portable run, or .deb/.rpm for your package manager." },
  { question: "Do I need Node.js, Python or a terminal?", answer: "No. The desktop app is a native installer with everything bundled — the tunnel agent runs inside it. Open the app and sign in there." },
  { question: "I used the old CLI — do I lose anything?", answer: "No. The app uses the same ~/.trqsh folder: your sign-in, saved config and tunnels carry over. The standalone CLI is no longer distributed (existing installs keep working for now, but get no new downloads or updates)." },
  { question: "How do I update the app?", answer: "Download the new installer from this page (or the link in the app's update check) and run it over the old install — your data in ~/.trqsh is untouched. The release page lists exactly what changed." },
];

export default function DownloadPage() {
  return (
    <div className="shell pb-20 pt-14 sm:pb-24 sm:pt-20">
      <header className="cli-download-header">
        <div>
          <p className="eyebrow">trqsh / Desktop app</p>
          <h1 aria-label="Your localhost. Now connected." className="page-heading mt-5"><AnimatedText text="Your localhost. Now connected." delay={80} /></h1>
          <p className="mt-6 max-w-xl text-base leading-relaxed text-secondary sm:text-lg">
            Bring your local apps to the internet. Install the desktop app, sign in,
            and create a public URL without touching a terminal.
          </p>
        </div>
        <a href={desktopReleaseUrl} className="cli-release-badge"><MonitorDown size={15} aria-hidden="true" /><span>Desktop v{site.desktopVersion}</span><ArrowUpRight size={13} aria-hidden="true" /></a>
      </header>
      <Reveal><SmartDownload /></Reveal>
      <div className="cli-feature-strip">
        {features.map(feature => <div key={feature.title} className="flex items-start gap-3">
          <feature.icon size={18} strokeWidth={1.5} className="mt-0.5 shrink-0 text-muted" aria-hidden="true" />
          <div><h2 className="text-sm font-medium">{feature.title}</h2><p className="mt-1.5 text-xs leading-relaxed text-secondary">{feature.text}</p></div>
        </div>)}
      </div>
      <section className="mt-16 sm:mt-20" aria-labelledby="first-tunnel">
        <Reveal className="mb-8 flex flex-wrap items-end justify-between gap-5">
          <div><p className="eyebrow">After installation</p><h2 id="first-tunnel" className="section-heading mt-3">From install to your first URL.</h2><p className="mt-4 max-w-2xl text-sm leading-relaxed text-secondary">Keep your local app running, then follow these steps in trqsh.</p></div>
          <Link href={`${site.docsUrl}/getting-started/quickstart`} className="text-link text-sm">Full quickstart <ArrowRight size={15} aria-hidden="true" /></Link>
        </Reveal>
        <div className="grid gap-8 lg:grid-cols-3">
          {[
            { number: "01", title: "Open the app", description: "Launch trqsh from your applications menu or system tray.", code: "trqsh desktop", label: "On your computer", note: "First launch walks you through sign-in. Closing the window parks trqsh in the tray with tunnels still running." },
            { number: "02", title: "Connect your account", description: "Sign in with GitHub or Google from inside the app.", code: "Sign in", label: "In the desktop app", note: "Already signed in through the old CLI? You are probably already connected — the app reuses ~/.trqsh." },
            { number: "03", title: "Start a tunnel", description: "Pick your running local app from the detected ports, or enter its port. Replace 3000 with yours.", code: "New tunnel → http://localhost:3000", label: "In the desktop app", note: "Copy the public URL from the tunnel card. Keep trqsh running while you share it." },
          ].map(step => <article key={step.number} className="cli-next-step">
            <span className="font-mono text-xs text-muted">{step.number}</span><h3 className="mt-4 text-base font-semibold">{step.title}</h3>
            <p className="mb-5 mt-2 text-sm leading-relaxed text-secondary">{step.description}</p>
            <CodeBlock code={step.code} label={step.label} wrap compact />
            <p className="mt-4 text-xs leading-relaxed text-muted">{step.note}</p>
          </article>)}
        </div>
      </section>
      <section className="mt-16 grid gap-8 border-t border-border pt-12 lg:grid-cols-[0.7fr_1fr] lg:gap-16" aria-labelledby="install-help">
        <div><p className="eyebrow">Good to know</p><h2 id="install-help" className="mt-3 text-2xl font-semibold tracking-tight">A smooth first run.</h2><p className="mt-4 text-sm leading-relaxed text-secondary">Installers, sign-in and updates — the essentials before you connect.</p><Link href={`${site.docsUrl}/getting-started/installation`} className="text-link mt-5 text-sm">Installation guide <ArrowRight size={15} aria-hidden="true" /></Link></div>
        <div>{faqs.map(faq => <details key={faq.question} className="cli-download-faq group"><summary>{faq.question}<ChevronDown size={16} className="shrink-0 group-open:rotate-180" aria-hidden="true" /></summary><p>{faq.answer}</p></details>)}</div>
      </section>
      <aside className="cli-desktop-notice">
        <Terminal size={20} strokeWidth={1.5} className="shrink-0 text-muted" aria-hidden="true" />
        <div><p className="text-sm font-medium">Coming from the CLI?</p><p className="mt-2 text-xs leading-relaxed text-secondary">The standalone command-line client is retired: <span className="font-mono">install.sh</span> / <span className="font-mono">install.ps1</span>, npm and pip installs are no longer published, and new agent builds open the desktop app instead of a terminal console. Existing CLI installs keep connecting for now, and everything in <span className="font-mono">~/.trqsh</span> carries over. See the <a className="underline underline-offset-4" href={`${site.docsUrl}/getting-started/installation`}>installation guide</a>.</p></div>
      </aside>
    </div>
  );
}
