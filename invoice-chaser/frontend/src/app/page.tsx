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
          <h1>Follow up on unpaid invoices.</h1>
          <p className="hero-copy">
            Schedule polite payment reminders and keep track of what’s outstanding.
            Record a payment and the remaining follow-ups are cancelled.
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

        <div className="hero-card" aria-label="Example invoice and follow-ups">
          <p className="preview-caption">Example invoice · INV-024</p>
          <div className="preview-invoice">
            <div>
              <h2>Website design</h2>
              <p className="preview-amount">$1,250.00</p>
            </div>
            <span className="status status-paid">Paid</span>
          </div>
          <ol className="preview-timeline">
            <li><strong>Payment due reminder</strong><span>Sent on the due date</span></li>
            <li><strong>Payment recorded</strong><span>Invoice marked paid</span></li>
            <li><strong>Next follow-up</strong><span>Cancelled</span></li>
          </ol>
        </div>
      </section>

      <section id="how-it-works" className="workflow-section">
        <h2>How it works</h2>
        <div className="workflow-grid">
          <article><h3>Add invoices</h3><p>Enter an invoice or upload a CSV with client details, due dates, and payment links.</p></article>
          <article><h3>Set your follow-ups</h3><p>Choose when reminders go out and edit the wording to suit your clients.</p></article>
          <article><h3>Record payments</h3><p>Mark an invoice paid to cancel queued reminders. Linked Stripe invoices can also update through a configured webhook.</p></article>
        </div>
      </section>
    </main>
  );
}
