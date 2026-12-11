import Link from "next/link";
import { footerLegalNav } from "@/lib/site";

export function SiteFooter() {
  return <footer className="site-footer shell">
    <div className="footer-line">
      <span className="footer-copyright">© {new Date().getFullYear()} trqsh</span>
      <nav aria-label="Legal">{footerLegalNav.map(item => <Link key={item.href} href={item.href}>{item.label}</Link>)}</nav>
    </div>
  </footer>;
}
