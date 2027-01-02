import type { Metadata } from "next";
import { notFound } from "next/navigation";
import HomePage from "../../page";

// Tagged landing links such as /from/hn or /from/reddit. The analytics we use
// drops query strings, so the source has to be part of the path to be counted.
export const metadata: Metadata = {
  alternates: { canonical: "/" },
  robots: { index: false, follow: true },
};

export default async function TaggedHomePage({
  params,
}: {
  params: Promise<{ source: string }>;
}) {
  const { source } = await params;
  if (!/^[a-z0-9-]{1,32}$/.test(source)) notFound();
  return <HomePage />;
}
