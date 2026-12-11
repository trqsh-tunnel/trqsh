import Link from "next/link";
import { JsonLd } from "@/components/json-ld";
import { siteGraph } from "@/lib/seo";
import { CommandStrip } from "@/components/command-strip";
import { AnimatedIllustration } from "@/components/animated-illustration";
import { FeatureIllustration1, FeatureIllustration2, FeatureIllustration3, TunnelIllustration } from "@/components/illustrations";
import { Reveal } from "@/components/reveal";
import { cardPlans } from "@/lib/plans";
import { formatBytes } from "@/lib/format";

const features = [
  { Illustration: FeatureIllustration1, title: "Share a preview", text: "Send a teammate the link, open your app on your phone, or demo before you deploy.", example: "https://tidy-otter.trqsh.uz" },
  { Illustration: FeatureIllustration2, title: "Catch webhooks", text: "See each request’s headers and body on your machine, then replay it while you debug.", example: "POST /webhooks/stripe 200 18ms" },
  { Illustration: FeatureIllustration3, title: "Reach SSH and databases", text: "Open TCP tunnels for SSH or a database. UDP and TLS come with paid plans.", example: "TCP :22   UDP :51820   TLS :443" },
];

export default function HomePage() {
  const free = cardPlans.find(plan => plan.code === "free")!;
  return <div className="shell home-page">
    <JsonLd data={siteGraph()} />
    <section className="home-hero" aria-labelledby="hero-heading">
      <div className="hero-copy">
        <h1 id="hero-heading" className="concept-heading">Run it here.<br />Share the link.</h1>
        <p className="hero-description">One command gives your local app a public HTTPS address. Preview it, test webhooks or reach SSH, without deploying anything.</p>
        <CommandStrip command="trqsh http 3000" prompt />
        <div className="hero-actions"><Link href="/download" className="sketch-button yellow">Get trqsh</Link><Link href="/docs/quickstart">Read the quickstart</Link></div>
        <p className="hero-free-note">Free plan: {free.max_concurrent_tunnels} tunnels, {formatBytes(free.max_bandwidth_bytes_mo)} a month, no credit card.</p>
      </div>
      <AnimatedIllustration><TunnelIllustration /></AnimatedIllustration>
    </section>
    <section className="home-features" aria-label="What you can do with trqsh">
      {features.map(({ Illustration, title, text, example }, index) => <Reveal as="article" key={title} delay={index * 100} className="home-feature">
        <Illustration /><h2>{title}</h2><p>{text}</p><code>{example}</code>
      </Reveal>)}
    </section>
  </div>;
}
