import { NextResponse, type NextRequest } from "next/server";
import { clearTokens } from "@/lib/session";
import { dashboardPath, safeDashboardNextPath } from "@/lib/paths";

// Where the dashboard sends a session the API no longer accepts. Redirecting
// straight to /login would loop: middleware sends anyone who still has session
// cookies away from /login, and the layout would send them back. Clearing the
// cookies first ends that.
export async function GET(req: NextRequest) {
  await clearTokens();
  const next = req.nextUrl.searchParams.get("next");
  const destination = `/login?error=expired${next ? `&next=${encodeURIComponent(safeDashboardNextPath(next))}` : ""}`;
  const response = new NextResponse(null, {
    status: 307,
    headers: { Location: dashboardPath(destination) },
  });
  response.headers.set("Cache-Control", "no-store");
  return response;
}
