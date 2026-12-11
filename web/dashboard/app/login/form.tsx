import { ArrowRight, ArrowUpRight, Github, ShieldCheck } from "lucide-react";
import { dashboardPath } from "@/lib/paths";
import { Logo } from "@/components/logo";
import { ThemeToggle } from "@/components/theme-toggle";
import { LoginIllustration } from "@/components/login-illustration";
import "./login.css";

const SITE = process.env.NEXT_PUBLIC_TRQSH_SITE_URL || "https://trqsh.uz";

function GoogleMark() {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
      <path d="M22.56 12.25c0-.73-.06-1.42-.19-2.09H12v3.96h5.92a5.07 5.07 0 0 1-2.2 3.32v2.76h3.56c2.08-1.92 3.28-4.74 3.28-7.95ZM12 23c2.97 0 5.46-.98 7.28-2.66l-3.56-2.76c-.98.66-2.23 1.06-3.72 1.06-2.87 0-5.31-1.94-6.18-4.55H2.15v2.85A11 11 0 0 0 12 23ZM5.82 14.09A6.6 6.6 0 0 1 5.48 12c0-.73.12-1.43.34-2.09V7.06H2.15A11 11 0 0 0 1 12c0 1.78.42 3.47 1.15 4.94l3.67-2.85ZM12 5.38c1.62 0 3.06.56 4.21 1.64l3.16-3.16A10.6 10.6 0 0 0 12 1a11 11 0 0 0-9.85 6.06l3.67 2.85C6.69 7.31 9.13 5.38 12 5.38Z" />
    </svg>
  );
}

export function LoginForm({ next, providers, error }: { next: string; providers: string[]; error?: string }) {
  return <div className="login-page">
    <a href="#sign-in" className="skip-link">Skip to sign in</a>
    <header className="login-header login-shell">
      <a href={SITE} aria-label="trqsh home"><Logo /></a>
      <nav className="login-header-actions" aria-label="Sign-in navigation"><a href={`${SITE}/docs`}>Docs <ArrowUpRight size={15} aria-hidden="true" /></a><a href={SITE}>Back to the website</a><ThemeToggle /></nav>
    </header>
    <main className="login-main login-shell">
      <section className="login-story" aria-labelledby="product-heading">
        <p className="login-eyebrow">LOCAL WORK. OPEN POSSIBILITIES.</p>
        <h2 id="product-heading">A little local.<br /> A lot possible.</h2>
        <p className="login-story-description">The idea is yours. The link is on us. Share your work, catch a webhook, and make something wonderful.</p>
        <LoginIllustration />
      </section>
      <section id="sign-in" tabIndex={-1} className="login-auth" aria-labelledby="login-heading">
        <div className="login-card-tab" aria-hidden="true">make yourself at home</div>
        <p className="login-eyebrow">YOUR TRQSH WORKSPACE</p>
        <h1 id="login-heading">Welcome back.</h1>
        <p className="login-auth-description">Your tunnels, domains, and bright ideas.<br />Right where you left them.</p>
        <div className="login-providers" aria-label="Sign-in providers">
          {providers.includes("github") && <a href={`${dashboardPath("/login/oauth/github")}?next=${encodeURIComponent(next)}`} className="login-provider login-provider-primary"><Github aria-hidden="true" /><span>Continue with GitHub</span><ArrowRight aria-hidden="true" /></a>}
          {providers.includes("google") && <a href={`${dashboardPath("/login/oauth/google")}?next=${encodeURIComponent(next)}`} className="login-provider"><GoogleMark /><span>Continue with Google</span><ArrowRight aria-hidden="true" /></a>}
        </div>
        {error && <p role="alert" className="login-notice login-error">{error}</p>}
        {providers.length === 0 && <div className="login-notice" role="status"><strong>Sign-in is taking a little break.</strong><p>Please try again in a moment.</p><a href={dashboardPath("/login")}>Try again <ArrowRight size={14} aria-hidden="true" /></a></div>}
        <div className="login-account-note"><ShieldCheck size={17} aria-hidden="true" /><p>Use a verified GitHub or Google account.<br />Your first sign-in creates your free workspace.</p></div>
        <div className="login-quickstart"><span>New around here?</span><a href={`${SITE}/docs/quickstart`}>Meet your first tunnel <ArrowUpRight size={15} aria-hidden="true" /></a></div>
      </section>
    </main>
    <footer className="login-footer login-shell"><div><span>© {new Date().getFullYear()} trqsh</span><p>A small app. A world of possibilities.</p></div><nav aria-label="Legal"><a href={`${SITE}/terms`}>Terms</a><a href={`${SITE}/privacy`}>Privacy</a><a href={`${SITE}/cookies`}>Cookies</a></nav></footer>
  </div>;
}
