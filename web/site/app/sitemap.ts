import type { MetadataRoute } from "next";
import { changelogCheckedOn } from "@/lib/changelog";
import { policyLinks, policyUpdatedOn } from "@/lib/policy-meta";
import { absoluteUrl } from "@/lib/seo";
import { docsNav } from "@/lib/docs-nav";

export const dynamic = "force-static";

// Every public, indexable page on the apex/www origin, as its canonical URL.
// Include the local guides so the website works as one self-contained app.
const pages: { path: string; lastModified?: string }[] = [
  { path: "/" },
  { path: "/docs" },
  ...docsNav.flatMap(group => group.items.map(item => ({ path: `/docs/${item.slug}` }))),
  { path: "/download" },
  { path: "/pricing" },
  { path: "/changelog", lastModified: changelogCheckedOn },
  ...policyLinks.map((link) => ({ path: link.href, lastModified: policyUpdatedOn })),
];

export default function sitemap(): MetadataRoute.Sitemap {
  return pages.map(({ path, lastModified }) => ({
    url: absoluteUrl(path),
    ...(lastModified && { lastModified }),
  }));
}
