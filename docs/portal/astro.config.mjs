import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";

export default defineConfig({
  site: "https://docs.trqsh.uz",
  integrations: [
    starlight({
      title: "trqsh Docs",
      favicon: "/favicon.ico",
      description:
        "Guides and references for connecting your local apps with trqsh",
      logo: {
        src: "./src/assets/logo.png",
        replacesTitle: false,
      },
      social: [
        {
          icon: "github",
          label: "GitHub",
          href: "https://github.com/trqsh-tunnel/trqsh",
        },
      ],
      customCss: ["./src/styles/custom.css"],
      sidebar: [
        {
          label: "Getting Started",
          items: [
            {
              label: "Introduction & Overview",
              slug: "getting-started/introduction",
            },
            {
              label: "Architecture Deep-Dive",
              slug: "getting-started/architecture",
            },
            { label: "Installation", slug: "getting-started/installation" },
            {
              label: "5-Minute Quickstart",
              slug: "getting-started/quickstart",
            },
          ],
        },
        {
          label: "Agent CLI & Console",
          items: [
            { label: "Interactive Console (TUI)", slug: "agent/console-tui" },
            { label: "Command & Flag Reference", slug: "agent/cli-reference" },
            { label: "Configuration File Spec", slug: "agent/configuration" },
            { label: "Local Loopback API (:4040)", slug: "agent/local-api" },
            { label: "Traffic Inspector & Replay", slug: "agent/inspector" },
            { label: "QR Remote Pairing", slug: "agent/remote-control" },
          ],
        },
        {
          label: "Tunnels & Protocols",
          items: [
            { label: "HTTP & WebSockets", slug: "tunnels/http-tunnels" },
            { label: "TCP & UDP Services", slug: "tunnels/tcp-udp-tunnels" },
            {
              label: "Reserved Subdomains",
              slug: "tunnels/reserved-subdomains",
            },
            { label: "Custom Domains & DNS", slug: "tunnels/custom-domains" },
            {
              label: "Webhooks & CI/CD Pipelines",
              slug: "tunnels/webhooks-ci",
            },
          ],
        },
        {
          label: "Edge Ingress (trqshd)",
          items: [
            { label: "Edge Architecture", slug: "edge/overview" },
            { label: "QUIC & Multiplexing", slug: "edge/transport-protocols" },
            {
              label: "Routing & Session Welding",
              slug: "edge/routing-and-sessions",
            },
          ],
        },
        {
          label: "Control Plane API",
          items: [
            {
              label: "Authentication & Tokens",
              slug: "control-api/authentication",
            },
            {
              label: "Interactive API Explorer",
              slug: "control-api/api-reference",
            },
            { label: "Cloud Web Dashboard", slug: "control-api/dashboard" },
          ],
        },
        {
          label: "Desktop App",
          items: [{ label: "Tauri Desktop Client", slug: "desktop/overview" }],
        },
        {
          label: "Self-Hosting & DevOps",
          items: [
            {
              label: "Local Docker Stack",
              slug: "self-hosting/docker-compose",
            },
            { label: "Production Deployment", slug: "self-hosting/production" },
            {
              label: "Observability & Metrics",
              slug: "self-hosting/observability",
            },
          ],
        },
        {
          label: "Security & Reference",
          items: [
            {
              label: "Security & Zero-Knowledge Model",
              slug: "reference/security",
            },
            {
              label: "Error Diagnostics & Resolution",
              slug: "reference/errors",
            },
          ],
        },
      ],
    }),
  ],
});
