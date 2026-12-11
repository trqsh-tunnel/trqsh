import type { Metadata } from "next";
import { QuickstartPage } from "@/components/quickstart-page";

export const metadata: Metadata = {
  title: "Documentation",
  description: "Get started with trqsh. Follow four simple steps to connect your local app, share a public HTTPS URL and check your first tunnel.",
};

export default function DocumentationPage() { return <QuickstartPage />; }
