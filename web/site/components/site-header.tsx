"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { loginUrl, primaryNav, signupUrl } from "@/lib/site";
import logo from "@/public/trqsh-logo.png";

const navigation = [...primaryNav, { label: "Changelog", href: "/changelog" }];

export function SiteHeader() {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const menuButton = useRef<HTMLButtonElement>(null);
  const header = useRef<HTMLElement>(null);
  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    if (!open) return;
    const close = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setOpen(false);
        menuButton.current?.focus();
      }
    };
    const outside = (event: PointerEvent) => {
      if (!header.current?.contains(event.target as Node)) setOpen(false);
    };
    const desktop = window.matchMedia("(min-width: 901px)");
    const resize = () => {
      if (desktop.matches) setOpen(false);
    };
    document.addEventListener("keydown", close);
    document.addEventListener("pointerdown", outside);
    desktop.addEventListener("change", resize);
    return () => {
      document.removeEventListener("keydown", close);
      document.removeEventListener("pointerdown", outside);
      desktop.removeEventListener("change", resize);
    };
  }, [open]);
  const active = (href: string) =>
    pathname === href || pathname.startsWith(`${href}/`);
  return (
    <header className="site-header shell" ref={header}>
      <nav className="site-navigation" aria-label="Main navigation">
        <Link href="/" className="wordmark" aria-label="trqsh home">
          <img src={logo.src} width={40} height={40} alt="" />
          <span>trqsh</span>
        </Link>
        <div className="desktop-navigation">
          {navigation.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              className={`navigation-link${active(item.href) ? " is-current" : ""}`}
              aria-current={active(item.href) ? "page" : undefined}
            >
              {item.label}
            </Link>
          ))}
        </div>
        <div className="navigation-actions">
          <a href={loginUrl} className="navigation-link sign-in">
            Sign in
          </a>
          <a href={signupUrl} className="sketch-button yellow">
            Start free
          </a>
          <button
            ref={menuButton}
            type="button"
            className="menu-toggle"
            aria-label={open ? "Close navigation" : "Open navigation"}
            aria-expanded={open}
            aria-controls="mobile-navigation"
            onClick={() => setOpen((value) => !value)}
          >
            <span />
            <span />
          </button>
        </div>
      </nav>
      {open && (
        <nav
          id="mobile-navigation"
          className="mobile-navigation"
          aria-label="Mobile navigation"
        >
          {navigation.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              onClick={() => setOpen(false)}
              aria-current={active(item.href) ? "page" : undefined}
            >
              {item.label}
              <span aria-hidden="true">↗</span>
            </Link>
          ))}
          <a href={loginUrl}>
            Sign in<span aria-hidden="true">↗</span>
          </a>
        </nav>
      )}
    </header>
  );
}
