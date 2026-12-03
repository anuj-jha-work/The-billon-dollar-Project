"use client";

import Link from "next/link";
import { SignInButton, Show } from "@clerk/nextjs";
import { useState } from "react";

export default function LandingPage() {
  const [monthlyOverdue, setMonthlyOverdue] = useState(5000);
  const recoveryEstimate = Math.round(monthlyOverdue * 0.2);

  return (
    <main className="landing">
      <header className="landing-nav">
        <Link className="brand" href="/">
          <span className="brand-mark">IC</span>
          <span>Invoice Chaser</span>
        </Link>
        <div className="landing-nav-actions">
          <Link className="nav-link" href="/dashboard">Product</Link>
          <Show when="signed-in">
            <Link className="button button-primary" href="/dashboard">Open dashboard</Link>
          </Show>
          <Show when="signed-out">
            <SignInButton mode="modal">
              <button className="button button-primary">Start free</button>
            </SignInButton>
          </Show>
        </div>
      </header>

      <section className="hero">
        <div>
          <p className="eyebrow">PAYMENT FOLLOW-UP, HANDLED</p>
          <h1>Spend less time chasing invoices.</h1>
          <p className="hero-copy">
            Send polite payment reminders on a schedule. Add invoices manually or
            from a CSV, and stop reminders as soon as a payment is recorded.
          </p>
          <div className="hero-actions">
            <Show when="signed-out">
              <SignInButton mode="modal">
                <button className="button button-primary">Start your free trial</button>
              </SignInButton>
            </Show>
            <Show when="signed-in">
              <Link className="button button-primary" href="/dashboard">Open dashboard</Link>
            </Show>
            <a className="muted" href="#how-it-works">See how it works</a>
          </div>
          <p className="muted" style={{ marginTop: 16 }}>14-day trial · No card required</p>
        </div>

        <div className="hero-card" aria-label="Reminder sequence product preview">
          <h2>One invoice. Four thoughtful touches.</h2>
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
        <h3>Estimate the overdue amount you could follow up on</h3>
        <label className="form-field">
          <span className="muted">Typical overdue invoices per month</span>
          <input
            className="field"
            type="number"
            min="0"
            step="250"
            value={monthlyOverdue}
            onChange={(event) => setMonthlyOverdue(Math.max(0, Number(event.target.value) || 0))}
          />
        </label>
        <p className="muted" style={{ margin: "12px 0 0" }}>
          At a 20% recovery assumption, the amount followed up on would be:
        </p>
        <p className="roi-result">{new Intl.NumberFormat(undefined, {
          style: "currency",
          currency: "USD",
          maximumFractionDigits: 0,
        }).format(recoveryEstimate)}</p>
        <p className="muted" style={{ marginBottom: 0 }}>Illustrative estimate, not a payment guarantee.</p>
      </section>
    </main>
  );
}