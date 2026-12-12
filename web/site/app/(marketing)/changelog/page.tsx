import type { Metadata } from "next";
import Link from "next/link";
import { ChangelogList } from "@/components/changelog-list";
import { changelogCheckedOn, changelogEntries, formatReleaseDate, publishedUpdates } from "@/lib/changelog";
import { ReleaseMarkdown } from "@/lib/release-markdown";
import "@/components/changelog.css";

export const metadata: Metadata = {
  title: "Changelog",
  description: "The latest trqsh desktop releases, website improvements, and CLI history. Explore new features, fixes, and release notes.",
};
export default function ChangelogPage() {
  return <div className="shell simple-page changelog-page">
    <header className="page-introduction"><h1 className="concept-heading">What’s new.</h1><p>New capabilities, small refinements, and fewer rough edges. Here’s what’s new in trqsh.</p></header>
    <ChangelogList entries={changelogEntries}>{publishedUpdates.map(release => <ReleaseMarkdown key={release.id} body={release.body || "No release notes were published for this version."} />)}</ChangelogList>
    <div className="changelog-provenance"><p>Desktop release notes come from the official repository; website updates link to their merged changes. Older CLI releases are preserved as history. See the <Link href="/docs/installation">installation guide</Link> for current downloads.</p><p>History checked <time dateTime={changelogCheckedOn}>{formatReleaseDate(changelogCheckedOn)}</time>. <a href="https://github.com/trqsh-tunnel/trqsh/releases">View desktop releases ↗</a></p></div>
  </div>;
}
