import { ArrowUpRight, ScanLine } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { DOCS_URL } from "@/components/nav-config";

export default function InspectPage() {
  const site = process.env.NEXT_PUBLIC_TRQSH_SITE_URL || "https://trqsh.uz";
  return (
    <div>
      <PageHeader
        eyebrow="Workspace"
        title="Request inspector"
        description="Get a closer look at what reaches your local app."
      />
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1.3fr)_minmax(240px,.7fr)]">
        <Card className="rise">
          <CardContent className="flex flex-col items-center px-6 py-12 text-center sm:px-10">
            <h2 className="mt-6 text-3xl">A closer look, right at home.</h2>
            <p className="mt-4 max-w-md text-lg leading-relaxed text-secondary">
              Open the Inspector in the trqsh desktop app to see request
              headers, bodies, and timing, then replay a request while you
              debug.
            </p>
            <a
              href={`${site}/download`}
              className="ui-button mt-7 inline-flex items-center gap-2 border-foreground bg-[#FFD84A] px-6 py-3 text-[#1B2347]"
            >
              Get the desktop app <ArrowUpRight size={16} aria-hidden="true" />
            </a>
          </CardContent>
        </Card>
        <Card className="rise">
          <CardHeader>
            <ScanLine size={22} className="mb-3 text-good" aria-hidden="true" />
            <CardTitle>Keep your debugging local.</CardTitle>
          </CardHeader>
          <CardContent>
            <ul className="space-y-4 text-base text-secondary">
              <li>See the request your app received.</li>
              <li>Check headers, payloads, and response timing.</li>
              <li>Replay it as you refine your code.</li>
            </ul>
            <a
              className="mt-7 inline-flex items-center gap-2 text-brand underline"
              href={`${DOCS_URL}/inspector`}
            >
              Inspector guide <ArrowUpRight size={15} aria-hidden="true" />
            </a>
          </CardContent>
        </Card>
      </div>
      <p className="mt-6 text-base text-muted">
        Cloud request history is not available in this workspace yet. Current
        traffic can be inspected in the desktop app.
      </p>
    </div>
  );
}
