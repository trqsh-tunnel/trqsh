import { Crown } from "lucide-react";
import { api, safe } from "@/lib/api";
import { PageHeader } from "@/components/page-header";
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";

export default async function MembersPage() {
  const account = await safe(api.account());
  const user = account?.user;
  const org = account?.orgs.find((o) => o.id === account.active_org) ?? account?.orgs[0];

  return (
    <div>
      <PageHeader
        eyebrow="Account"
        title="Members"
        description="People with access to your organization."
      />

      <Card className="rise">
        <CardHeader>
          <CardTitle>{org?.name ?? "Your organization"}</CardTitle>
          <CardDescription>People with access to this organization.</CardDescription>
        </CardHeader>
        <CardContent>
          <ul className="divide-y divide-border rounded-xl border border-border">
            <li className="flex items-center justify-between gap-3 px-4 py-3.5">
              <div className="flex min-w-0 items-center gap-3">
                <span
                  aria-hidden="true"
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-foreground text-sm font-semibold text-page"
                >
                  {(user?.name || user?.email || "?").slice(0, 1).toUpperCase()}
                </span>
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium">{user?.name || "You"}</p>
                  <p className="truncate text-xs text-secondary">{user?.email}</p>
                </div>
              </div>
              <Badge variant="default">
                <Crown className="h-3 w-3" aria-hidden="true" /> Owner
              </Badge>
            </li>
          </ul>
        </CardContent>
      </Card>

      <p className="mt-4 max-w-2xl text-xs leading-relaxed text-muted">
        You can’t invite other people yet.
      </p>
    </div>
  );
}
