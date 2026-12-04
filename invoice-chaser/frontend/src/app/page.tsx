"use client";

import Link from "next/link";
import { SignInButton, Show } from "@clerk/nextjs";

export default function LandingPage() {
  return (
    <main className="landing">
      <header className="landing-nav">
        <Link className="brand" href="/">
          <span className="brand-mark">IC</span>
          <span>Invoice Chaser</span>
        </Link>
        <div className="landing-nav-actions">
          <a className="nav-link" href="#how-it-works">How it works</a>
          <Show when="signed-in">
            <Link className="button button-primary" href="/dashboard">Open dashboard</Link>
          </Show>
          <Show when="signed-out">
            <SignInButton mode="modal">
              <button className="button button-primary">Sign in</button>
            </SignInButton>
          </Show>
        </div>
      </header>

      <section className="hero">
        <div>
          <h1>Spend less time chasing invoices.</h1>
          <p className="hero-copy">
            Import invoices, set a follow-up schedule, and see what is still unpaid
            in one dashboard.
          </p>
          <div className="hero-actions">
            <Show when="signed-out">
              <SignInButton mode="modal">
                <button className="button button-primary">Open your workspace</button>
              </SignInButton>
            </Show>
            <Show when="signed-in">
              <Link className="button button-primary" href="/dashboard">Open dashboard</Link>
            </Show>
            <a className="muted" href="#how-it-works">See how it works</a>
          </div>
        </div>

        <div className="hero-card" aria-label="Reminder sequence product preview">
          <h2>Default reminder schedule</h2>
          <div className="preview-row"><span>3 days before</span><strong>Upcoming invoice</strong></div>
          <div className="preview-row"><span>Due date</span><strong>Payment due today</strong></div>
          <div className="preview-row"><span>3 days overdue</span><strong>Quick follow-up</strong></div>
          <div className="preview-row"><span>7 days overdue</span><strong>Final reminder</strong></div>
          <p className="muted" style={{ margin: "8px 0 0", lineHeight: 1.6 }}>
            Mark an invoice paid and its queued reminders are cancelled.
          </p>
        </div>
      </section>

      <section id="how-it-works" className="roi-card">
        <h3>How it works</h3>
        <div className="preview-row"><strong>Add invoices</strong><span>Enter one invoice or upload a CSV.</span></div>
        <div className="preview-row"><strong>Set follow-ups</strong><span>Edit the timing and wording in Reminder sequence.</span></div>
        <div className="preview-row"><strong>Record payment</strong><span>Mark an invoice paid to cancel its queued reminders.</span></div>
      </section>
    </main>
  );
}

