"use client";

import Link from "next/link";
import { Show, SignInButton, UserButton } from "@clerk/nextjs";

const navigation = [
  { href: "/dashboard", label: "Overview" },
  { href: "/import", label: "Import invoices" },
  { href: "/sequences", label: "Reminder sequence" },
  { href: "/settings", label: "Settings" },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  return (
    <div className="app-frame">
      <Show when="signed-in">
        <aside className="sidebar">
          <Link className="brand" href="/dashboard">
            <span className="brand-mark">IC</span>
            <span>Invoice Chaser</span>
          </Link>
          <nav aria-label="Main navigation">
            {navigation.map((item) => (
              <Link className="nav-link" href={item.href} key={item.href}>
                {item.label}
              </Link>
            ))}
          </nav>
          <div className="sidebar-note">
            Follow-ups go out on schedule and stop when you mark an invoice paid.
          </div>
        </aside>
        <main className="workspace">
          <header className="topbar">
            <span className="topbar-title">Accounts receivable</span>
            <UserButton />
          </header>
          <div className="page-content">{children}</div>
        </main>
      </Show>
      <Show when="signed-out">
        <main className="sign-in-wall">
          <Link className="brand" href="/">
            <span className="brand-mark">IC</span>
            <span>Invoice Chaser</span>
          </Link>
          <h1>Sign in to your workspace</h1>
          <p>Manage invoices and scheduled payment reminders in one place.</p>
          <SignInButton mode="modal">
            <button className="button button-primary">Sign in</button>
          </SignInButton>
        </main>
      </Show>
    </div>
  );
}
