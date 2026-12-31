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
const desktopVersion = process.env.TRQSH_DESKTOP_VERSION || "0.3.5";
// Telegram handle (without @) for support and pay-as-you-go questions. Paid
// plans are bought in the dashboard (see billingUrl below), not here.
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
  // Support contact. Card payments run through Polar in the dashboard.
  telegram,
  telegramUrl: `https://t.me/${telegram}`,
} as const;

/**
 * Free trial on an account's first subscription, in days. It needs a card. Must
 * match the control API's default; a Go test in internal/api compares them.
 */
export const TRIAL_DAYS = 7;
export const loginUrl = `${dashboardUrl}/login`;
/**
 * The dashboard's billing page, where paid plans are bought (Polar checkout).
 * It goes through /login because that keeps the destination for signed-out
 * buyers; the dashboard sends anyone already signed in straight on to `next`.
 */
export const billingUrl = (cadence: "monthly" | "annual" = "monthly") =>
  `${dashboardUrl}/login?next=${encodeURIComponent(`/billing?cadence=${cadence}`)}`;
/** OAuth deep-links straight into the control API (Part 05). */
export const oauthUrl = (provider: "github" | "google") =>
  `${apiUrl}/v1/auth/oauth/${provider}`;

// The header keeps only the destinations people come for. Changelog,
// references and legal pages live in the footer.
export const primaryNav = [
  { label: "Docs", href: "/docs" },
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
      { label: "Quickstart", href: "/docs/quickstart" },
      { label: "Installation", href: "/docs/installation" },
      { label: "Desktop app", href: "/docs/desktop-gui" },
      { label: "CLI reference", href: "/docs/cli-reference" },
      { label: "API reference", href: "/docs/api" },
      { label: "Self-hosting", href: "/docs/self-hosting" },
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
