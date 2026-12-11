// Central site configuration: brand strings, deploy-time URLs, and navigation.
// All external destinations resolve from next.config.mjs `env` (public defaults),
// so the same build points at dev or prod by setting env vars — never hardcode.

const dashboardUrl = process.env.TRQSH_DASHBOARD_URL || "https://app.trqsh.uz";
const apiUrl = process.env.TRQSH_API_URL || "https://api.trqsh.uz";
// Source and the desktop app's desktop-v* releases live in the main monorepo.
// Desktop-only distribution (plan/13): the standalone CLI's dedicated release
// repo (trqsh-tunnel/trqshcli), npm/PyPI packages and shell installers are no
// longer linked from the site; downloads point at desktop-v* assets here.
const githubRepo = process.env.TRQSH_GITHUB_REPO || "trqsh-tunnel/trqsh";
const siteUrl = process.env.TRQSH_SITE_URL || "https://trqsh.uz";
const docsUrl = process.env.TRQSH_DOCS_URL || "https://docs.trqsh.uz";
// Latest desktop release (tags are desktop-v<version> on githubRepo) — drives
// direct installer URLs in lib/downloads.ts. Independent of the frozen CLI stream.
const desktopVersion = process.env.TRQSH_DESKTOP_VERSION || "0.3.2";
// Telegram handle (without @) users message to buy/upgrade a plan. There is no
// self-serve checkout; the /upgrade page routes people here.
const telegram = (process.env.TRQSH_TELEGRAM || "hamroqulovv").replace(
  /^@/,
  "",
);

export const site = {
  name: "trqsh",
  // The name given to search engines in structured data. The wordmark and
  // page titles are lowercase `trqsh`; that spelling is sent as an alternate.
  structuredName: "TRQSH",
  supportEmail: "hello@trqsh.uz",
  tagline: "Your localhost, live on the internet.",
  description:
    "Bring your localhost to the internet with the trqsh desktop app. Share development servers, receive webhooks, and connect TCP or UDP services from one workspace.",
  desktopVersion,
  siteUrl,
  docsUrl,
  dashboardUrl,
  apiUrl,
  githubRepo,
  githubUrl: `https://github.com/${githubRepo}`,
  githubOrgUrl: `https://github.com/${githubRepo.split("/")[0]}`,
  // Public wildcard where tunnels appear (Part 00 §1); shown in examples.
  tunnelDomain: process.env.TRQSH_BASE_DOMAIN || "trqsh.uz",
  // NOTE (plan/13): /install.sh and /install.ps1 on this origin now serve
  // deprecation stubs (see public/install.sh) — they install nothing.
  // Sales/upgrade contact (manual, Telegram-only — no Stripe).
  telegram,
  telegramUrl: `https://t.me/${telegram}`,
} as const;

/** Where "Start free" / "Sign up" go — the dashboard's GitHub/Google OAuth entry (Part 06/05). */
export const signupUrl = `${dashboardUrl}/login`;
export const loginUrl = `${dashboardUrl}/login`;
/** OAuth deep-links straight into the control API (Part 05). */
export const oauthUrl = (provider: "github" | "google") =>
  `${apiUrl}/v1/auth/oauth/${provider}`;

// The header keeps only the destinations people come for. Changelog,
// references and legal pages live in the footer.
export const primaryNav = [
  { label: "Docs", href: docsUrl, external: true },
  { label: "Download", href: "/download" },
  { label: "Pricing", href: "/pricing" },
] as const;

// Four even groups, so the footer reads as a 2×2 grid on phones and four
// columns on wider screens. Contact lives under Community.
export const footerNav: {
  title: string;
  links: { label: string; href: string; external?: boolean }[];
}[] = [
  {
    title: "Product",
    links: [
      { label: "Download", href: "/download" },
      { label: "Pricing", href: "/pricing" },
      { label: "Dashboard", href: site.dashboardUrl, external: true },
    ],
  },
  {
    title: "Docs",
    links: [
      { label: "Overview", href: docsUrl, external: true },
      { label: "Quickstart", href: `${docsUrl}/getting-started/quickstart`, external: true },
      { label: "Installation", href: `${docsUrl}/getting-started/installation`, external: true },
      { label: "Desktop app", href: `${docsUrl}/desktop/overview`, external: true },
      { label: "API reference", href: `${docsUrl}/control-api/api-reference`, external: true },
      { label: "Self-hosting", href: `${docsUrl}/self-hosting/docker-compose`, external: true },
    ],
  },
  {
    title: "Resources",
    links: [
      { label: "Changelog", href: "/changelog" },
      { label: "Diagnostics", href: `${docsUrl}/reference/errors`, external: true },
      { label: "Security", href: `${docsUrl}/reference/security`, external: true },
    ],
  },
  {
    title: "Community",
    links: [
      { label: "GitHub", href: site.githubUrl, external: true },
      { label: "Telegram", href: site.telegramUrl, external: true },
      { label: "Email", href: `mailto:${site.supportEmail}` },
    ],
  },
];

export const footerLegalNav = [
  { label: "Terms", href: "/terms" },
  { label: "Privacy", href: "/privacy" },
  { label: "Cookies", href: "/cookies" },
  { label: "Acceptable use", href: "/acceptable-use" },
] as const;
